package test

import (
	"errors"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/creates"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/login"
	"github.com/miruken-go/miruken/v2/security/login/callback"
	"github.com/miruken-go/miruken/v2/security/password"
	"github.com/miruken-go/miruken/v2/security/principal"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errRefused = errors.New("refused")

// refusingModule fails to log anyone in.
type refusingModule struct{}

func (m *refusingModule) Constructor(
	_ *struct {
		creates.It `key:"test.refuse"`
	},
) {
}

func (m *refusingModule) Login(security.MutableSubject, miruken.Handler) error {
	return errRefused
}

func (m *refusingModule) Logout(security.MutableSubject, miruken.Handler) error {
	return nil
}

func answers(t *testing.T, user, pass string) miruken.Handler {
	t.Helper()
	ctx, err := setup.New(password.Feature()).Context()
	require.NoError(t, err)
	return miruken.AddHandlers(ctx,
		callback.NameHandler{Name: user},
		callback.PasswordHandler{Password: []byte(pass)})
}

func module(credentials any) login.ModuleEntry {
	return login.ModuleEntry{
		Module:  "login.pwd",
		Options: map[string]any{"Credentials": credentials},
	}
}

func authenticate(
	t *testing.T, handler miruken.Handler, flow ...login.ModuleEntry,
) (*login.Context, []principal.User, error) {
	t.Helper()
	ctx, err := login.NewFlow(flow)
	require.NoError(t, err)
	subject, err := ctx.Login(handler).Await()
	if err != nil {
		return ctx, nil, err
	}
	return ctx, principal.Find[principal.User](subject), nil
}

func TestCredentialOptions(t *testing.T) {
	handler := answers(t, "ada", "secret")

	for name, credentials := range map[string]any{
		"by username": map[string]any{"ada": " secret "},
		"as pairs": []any{
			map[string]any{"UserName": "bob", "Password": "x"},
			map[string]any{"UserName": "ada", "Password": "secret"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, users, err := authenticate(t, handler, module(credentials))
			require.NoError(t, err)
			assert.Equal(t, []principal.User{"ada"}, users)
		})
	}

	for name, c := range map[string]struct {
		credentials any
		err         error
	}{
		"not a collection":  {"ada:secret", password.ErrInvalidCredentialsOption},
		"not a pair":        {[]any{"ada"}, password.ErrInvalidCredentialsOption},
		"blank username":    {map[string]any{" ": "x"}, password.ErrInvalidUsername},
		"username not text": {[]any{map[string]any{"username": 1}}, password.ErrInvalidUsername},
		"no password":       {[]any{map[string]any{"username": "a"}}, password.ErrInvalidPassword},
		"password not text": {[]any{map[string]any{"password": 1}}, password.ErrInvalidPassword},
		"blank password":    {map[string]any{"a": "  "}, password.ErrInvalidPassword},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := authenticate(t, handler, module(c.credentials))
			assert.ErrorIs(t, err, c.err)
		})
	}
}

func TestPasswordLogout(t *testing.T) {
	mine := module(map[string]any{"ada": "secret"})
	others := module(map[string]any{"bob": "x"})

	t.Run("removes the user", func(t *testing.T) {
		// Logging out clears the password, so each needs its own.
		handler := answers(t, "ada", "secret")
		ctx, _, err := authenticate(t, handler, mine)
		require.NoError(t, err)
		subject, err := ctx.Logout(handler).Await()
		require.NoError(t, err)
		assert.Empty(t, principal.Find[principal.User](subject))
		assert.Empty(t, subject.Credentials())
	})

	t.Run("with a module which did not match", func(t *testing.T) {
		handler := answers(t, "ada", "secret")
		ctx, users, err := authenticate(t, handler, others, mine)
		require.NoError(t, err)
		assert.Equal(t, []principal.User{"ada"}, users)
		_, err = ctx.Logout(handler).Await()
		require.NoError(t, err)
	})

	t.Run("before logging in", func(t *testing.T) {
		handler := answers(t, "ada", "secret")
		ctx, err := login.NewFlow(login.Flow{mine})
		require.NoError(t, err)
		_, err = ctx.Logout(handler).Await()
		assert.ErrorContains(t, err, "login must succeed first")
	})

	t.Run("after a later module failed", func(t *testing.T) {
		handler := answers(t, "ada", "secret")
		_, _, err := authenticate(t, handler, others,
			login.ModuleEntry{Module: "login.missing"})
		assert.Error(t, err)

		setupCtx, err := setup.New(password.Feature()).Specs(&refusingModule{}).Context()
		require.NoError(t, err)
		refused := miruken.AddHandlers(setupCtx,
			callback.NameHandler{Name: "ada"},
			callback.PasswordHandler{Password: []byte("secret")})
		ctx, err := login.NewFlow(login.Flow{others, {Module: "test.refuse"}})
		require.NoError(t, err)
		_, err = ctx.Login(refused).Await()
		var failed login.Error
		require.ErrorAs(t, err, &failed)
		assert.ErrorIs(t, err, errRefused)
	})
}

func TestMapVerifyPassword(t *testing.T) {
	users := password.Map{"bob": []byte("secret"), "none": nil}
	assert.True(t, users.VerifyPassword("bob", []byte("secret")))
	for _, wrong := range []string{"", "secre", "secrets", "Secret"} {
		assert.False(t, users.VerifyPassword("bob", []byte(wrong)), wrong)
	}
	assert.False(t, users.VerifyPassword("nobody", nil))
	assert.False(t, users.VerifyPassword("nobody", []byte("secret")))
	assert.True(t, users.VerifyPassword("none", []byte{}))
}
