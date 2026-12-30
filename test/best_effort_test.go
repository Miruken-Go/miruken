package test

import (
	"errors"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

// Each request fails with the error it carries, now or through a promise.
type (
	failsNow   struct{ err error }
	failsLater struct{ err error }
	answers    struct{ value string }
	grumbler   struct{}
)

func (grumbler) Now(_ *handles.It, f failsNow) miruken.HandleResult {
	return miruken.NotHandled.WithError(f.err)
}

func (grumbler) Later(_ *handles.It, f failsLater) *promise.Promise[any] {
	return promise.Reject[any](f.err)
}

func (grumbler) Answer(_ *handles.It, a answers) *promise.Promise[string] {
	return promise.Resolve(a.value)
}

func TestBestEffortTreatsAsyncFailuresLikeSyncOnes(t *testing.T) {
	ctx, err := setup.New().Specs(&grumbler{}).Context()
	require.NoError(t, err)
	bestEffort := miruken.BuildUp(ctx, miruken.BestEffort)

	run := func(request any) error {
		p, err := miruken.Command(bestEffort, request)
		if err == nil && p != nil {
			_, err = p.Await()
		}
		return err
	}

	rejected := &miruken.RejectedError{Callback: "no"}
	notHandled := &miruken.NotHandledError{Callback: "no"}
	boom := errors.New("boom")
	for name, declined := range map[string]error{
		"Rejected": rejected, "NotHandled": notHandled,
	} {
		require.NoError(t, run(failsNow{declined}), "sync "+name)
		require.NoError(t, run(failsLater{declined}), "async "+name)
	}
	require.ErrorIs(t, run(failsNow{boom}), boom, "a real failure is reported")
	require.ErrorIs(t, run(failsLater{boom}), boom, "a real failure is reported")

	value, pv, err := miruken.Execute[string](bestEffort, answers{"yes"})
	require.NoError(t, err)
	if pv != nil {
		value, err = pv.Await()
		require.NoError(t, err)
	}
	require.Equal(t, "yes", value)

	// Without BestEffort the failure still reaches the caller.
	p, err := miruken.Command(ctx, failsLater{rejected})
	require.NoError(t, err)
	_, err = p.Await()
	require.ErrorAs(t, err, &rejected)
}
