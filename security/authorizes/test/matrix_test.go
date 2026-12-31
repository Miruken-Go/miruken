package test

import (
	"errors"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/constraint"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/authorizes"
	"github.com/miruken-go/miruken/v2/security/principal"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Access is decided the same way however the policy and handler run.

type (
	verdict int

	// door says how it is guarded and opened.
	door struct {
		policy       verdict
		asyncPolicy  bool
		asyncHandler bool
		ran          *bool
	}

	// asyncDoor is opened by a handler which returns a promise.
	asyncDoor struct{ door }

	doorman struct{}

	doorPolicy struct{}
)

const (
	grant verdict = iota
	deny
	fail  // the policy returns an error
	crash // the policy panics
)

var errPolicy = errors.New("policy unavailable")

func (d *doorman) Open(
	_ *struct {
		handles.It
		authorizes.Required
	}, door *door,
) string {
	*door.ran = true
	return "opened"
}

func (d *doorman) OpenAsync(
	_ *struct {
		handles.It
		authorizes.Required
	}, door *asyncDoor,
) *promise.Promise[string] {
	return promise.Then(promise.Resolve(0), func(int) string {
		*door.ran = true
		return "opened"
	})
}

func decide(d door) *promise.Promise[bool] {
	answer := func() bool {
		if d.policy == fail || d.policy == crash {
			panic(errPolicy)
		}
		return d.policy == grant
	}
	return promise.Then(promise.Resolve(0), func(int) bool { return answer() })
}

func (p *doorPolicy) Door(_ *authorizes.It, d *door) (any, error) {
	return policyResult(*d)
}

func (p *doorPolicy) AsyncDoor(_ *authorizes.It, d *asyncDoor) (any, error) {
	return policyResult(d.door)
}

func policyResult(d door) (any, error) {
	if d.asyncPolicy {
		return decide(d), nil
	}
	switch d.policy {
	case fail:
		return nil, errPolicy
	case crash:
		panic(errPolicy)
	default:
		return d.policy == grant, nil
	}
}

func open(h miruken.Handler, d door) (result string, err error) {
	var callback any = &d
	if d.asyncHandler {
		callback = &asyncDoor{d}
	}
	defer func() {
		if r := recover(); r != nil {
			err = promise.Recovered(r)
		}
	}()
	result, pr, err := miruken.Execute[string](h, callback)
	if err == nil && pr != nil {
		result, err = pr.Await()
	}
	return result, err
}

func TestAccessMatrix(t *testing.T) {
	ctx, err := setup.New().Specs(&doorman{}, &doorPolicy{}).Context()
	require.NoError(t, err)

	names := map[verdict]string{
		grant: "grant", deny: "deny", fail: "error", crash: "panic",
	}
	kind := map[bool]string{false: "sync", true: "async"}
	for verdict, name := range names {
		for _, asyncPolicy := range []bool{false, true} {
			for _, asyncHandler := range []bool{false, true} {
				for _, system := range []bool{false, true} {
					name := name + ", " + kind[asyncPolicy] + " policy, " +
						kind[asyncHandler] + " handler"
					var subject security.Subject = security.NewSubject()
					if system {
						name += ", system"
						subject = security.SystemSubject
					}
					t.Run(name, func(t *testing.T) {
						ran := false
						result, err := open(
							miruken.BuildUp(ctx, provides.With(subject)),
							door{verdict, asyncPolicy, asyncHandler, &ran})
						// The system is not asked.
						if system || verdict == grant {
							require.NoError(t, err)
							assert.Equal(t, "opened", result)
							assert.True(t, ran)
							return
						}
						require.Error(t, err)
						assert.Empty(t, result)
						assert.False(t, ran, "handler ran without access")
						var denied *authorizes.AccessDeniedError
						if verdict == deny {
							require.ErrorAs(t, err, &denied)
							assert.Contains(t, denied.Error(), "access denied")
						} else {
							assert.ErrorIs(t, err, errPolicy)
							assert.False(t, errors.As(err, &denied))
						}
					})
				}
			}
		}
	}
}

func TestAccessArguments(t *testing.T) {
	ctx, err := setup.New().Context()
	require.NoError(t, err)
	assert.Panics(t, func() { _, _, _ = authorizes.Access(nil, 1) })
	assert.Panics(t, func() { _, _, _ = authorizes.Access(ctx, nil) })
	var builder authorizes.Builder
	assert.Panics(t, func() { builder.ForAction(nil) })
	assert.Equal(t, "authorizes {Amount:5}",
		builder.ForAction(Withdraw{Amount: 5}).Build().String())
}

type (
	vault struct{ name string }

	audit struct{}

	banker struct{}

	// tellers and system each supply a subject asynchronously.
	tellers struct{}

	system struct{}
)

// Vault requires principals as well as a policy.
func (b *banker) Vault(
	_ *struct {
		handles.It
		authorizes.Required
		principal.Role  `name:"teller"`
		principal.Group `name:"staff"`
	}, v *vault,
) string {
	return v.name
}

// Audit asks only the policy named "fast".
func (b *banker) Audit(
	_ *struct {
		handles.It
		authorizes.Required `policy:"fast"`
	}, _ *audit,
) string {
	return "audited"
}

func (b *banker) AllowVault(_ *authorizes.It, _ *vault) bool { return true }

func (b *banker) SlowAudit(_ *authorizes.It, _ *audit) bool { return false }

func (b *banker) FastAudit(
	_ *struct {
		authorizes.It
		constraint.Named `name:"fast"`
	}, _ *audit,
) bool {
	return true
}

func (*tellers) Subject(_ *provides.It) *promise.Promise[security.Subject] {
	return later[security.Subject](security.NewSubject(security.WithPrincipals(
		principal.Role("teller"), principal.Group("staff"))))
}

func (*system) Subject(_ *provides.It) *promise.Promise[security.Subject] {
	return later[security.Subject](security.SystemSubject)
}

func later[T any](value T) *promise.Promise[T] {
	return promise.Then(promise.Resolve(0), func(int) T { return value })
}

func TestRequiredPrincipals(t *testing.T) {
	ctx, err := setup.New().Specs(&banker{}).Context()
	require.NoError(t, err)

	for name, c := range map[string]struct {
		principals []security.Principal
		granted    bool
	}{
		"none":       {nil, false},
		"role only":  {[]security.Principal{principal.Role("teller")}, false},
		"group only": {[]security.Principal{principal.Group("staff")}, false},
		"same name, other kind": {[]security.Principal{
			principal.Group("teller"), principal.Role("staff")}, false},
		"both": {[]security.Principal{
			principal.Role("teller"), principal.Group("staff")}, true},
	} {
		t.Run(name, func(t *testing.T) {
			h := miruken.BuildUp(ctx, provides.With(security.NewSubject(
				security.WithPrincipals(c.principals...))))
			result, _, err := miruken.Execute[string](h, &vault{"gold"})
			if c.granted {
				require.NoError(t, err)
				assert.Equal(t, "gold", result)
			} else {
				var denied *authorizes.AccessDeniedError
				assert.ErrorAs(t, err, &denied)
				assert.Empty(t, result)
			}
		})
	}
}

func TestRequiredNamedPolicy(t *testing.T) {
	ctx, err := setup.New().Specs(&banker{}).Context()
	require.NoError(t, err)
	h := miruken.BuildUp(ctx, provides.With(security.NewSubject()))
	result, _, err := miruken.Execute[string](h, &audit{})
	require.NoError(t, err)
	assert.Equal(t, "audited", result)
}

func TestAsyncSubject(t *testing.T) {
	for _, provider := range []any{&tellers{}, &system{}} {
		ctx, err := setup.New().Specs(&banker{}, provider).Context()
		require.NoError(t, err)
		result, pr, err := miruken.Execute[string](ctx, &vault{"gold"})
		require.NoError(t, err)
		require.NotNil(t, pr)
		result, err = pr.Await()
		require.NoError(t, err)
		assert.Equal(t, "gold", result)
	}
}
