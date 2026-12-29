package test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
)

// Tests for how the results of a binding are processed when it declares
// no constraints and no filters of its own.  The default filter pipeline
// still unwraps promises before effects are applied and turns a returned
// error into the outcome of the dispatch.

type (
	rpTrail struct{ steps []string }

	// rpAudit is an effect that records it was applied.
	rpAudit struct{ trail *rpTrail }

	rpPay     struct{ trail *rpTrail }
	rpShip    struct{ trail *rpTrail }
	rpShipped struct{ trail *rpTrail }
	rpLater   struct{ trail *rpTrail }
	rpEvent   struct{ trail *rpTrail }

	rpPayer    struct{}
	rpShipper  struct{}
	rpNotifier struct{}
	rpDeferrer struct{}

	rpDep      struct{ from string }
	rpDecliner struct{}
	rpFallback struct{}
	rpRejecter struct{}
	rpListener struct{}
)

func (a *rpAudit) Apply(miruken.HandleContext) {
	a.trail.steps = append(a.trail.steps, "audit")
}

// Pay fails, so its audit effect must not be applied.
func (*rpPayer) Pay(_ *handles.It, pay *rpPay) (*promise.Promise[string], *rpAudit) {
	return promise.Reject[string](errors.New("card declined")), &rpAudit{pay.trail}
}

// Ship fails, so nothing must be cascaded.
func (*rpShipper) Ship(_ *handles.It, ship *rpShip) (*promise.Promise[string], *miruken.CascadeEffect) {
	return promise.Reject[string](errors.New("no stock")),
		miruken.Cascade(&rpShipped{ship.trail})
}

func (*rpNotifier) Shipped(_ *handles.It, shipped *rpShipped) {
	shipped.trail.steps = append(shipped.trail.steps, "notified")
}

// Later promises an effect.
func (*rpDeferrer) Later(_ *handles.It, later *rpLater) *promise.Promise[any] {
	return promise.Resolve[any](&rpAudit{later.trail})
}

func (*rpDecliner) Dep(_ *provides.It) (*rpDep, error) {
	return nil, &miruken.NotHandledError{Callback: "decliner"}
}

func (*rpFallback) Dep(_ *provides.It) *rpDep {
	return &rpDep{"fallback"}
}

func (*rpRejecter) On(_ *handles.It, event *rpEvent) error {
	event.trail.steps = append(event.trail.steps, "rejecter")
	return &miruken.RejectedError{Callback: "rejecter"}
}

func (*rpListener) On(_ *handles.It, event *rpEvent) {
	event.trail.steps = append(event.trail.steps, "listener")
}

// rpSetup registers each handler both by spec and as an instance,
// without inference, so dispatch reaches its bindings directly.
func rpSetup(t *testing.T, handlers ...any) miruken.Handler {
	t.Helper()
	handler, err := setup.New(api.Feature()).
		Specs(handlers...).
		Handlers(handlers...).
		WithoutInference().
		Context()
	require.NoError(t, err)
	return handler
}

func rpCommand(t *testing.T, handler miruken.Handler, command any) (any, error) {
	t.Helper()
	pending, err := miruken.Command(handler, command)
	if pending != nil {
		return pending.Await()
	}
	return nil, err
}

func TestFailedPromiseDoesNotApplyEffect(t *testing.T) {
	trail := &rpTrail{}

	_, err := rpCommand(t, rpSetup(t, &rpPayer{}), &rpPay{trail})

	require.ErrorContains(t, err, "card declined")
	require.Empty(t, trail.steps)
}

func TestFailedPromiseDoesNotCascade(t *testing.T) {
	trail := &rpTrail{}

	_, err := rpCommand(t, rpSetup(t, &rpShipper{}, &rpNotifier{}), &rpShip{trail})

	require.ErrorContains(t, err, "no stock")
	require.Empty(t, trail.steps)
}

func TestPromisedEffectIsApplied(t *testing.T) {
	trail := &rpTrail{}

	result, err := rpCommand(t, rpSetup(t, &rpDeferrer{}), &rpLater{trail})

	require.NoError(t, err)
	require.Nil(t, result)
	require.Equal(t, []string{"audit"}, trail.steps)
}

func TestDecliningProviderLetsTheNextAnswer(t *testing.T) {
	handler := rpSetup(t, &rpDecliner{}, &rpFallback{})

	dep, _, ok, err := miruken.Resolve[*rpDep](handler)

	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "fallback", dep.from)
}

func TestRejectingSubscriberDoesNotStopOthers(t *testing.T) {
	trail := &rpTrail{}
	handler := rpSetup(t, &rpRejecter{}, &rpListener{})

	_, err := api.Publish(handler, &rpEvent{trail})

	require.NoError(t, err)
	require.Equal(t, []string{"rejecter", "listener"}, trail.steps)
}
