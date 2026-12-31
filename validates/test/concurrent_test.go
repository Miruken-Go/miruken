package test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/miruken-go/miruken/v2/validates"
	"github.com/stretchr/testify/require"
)

type (
	Parcel       struct{ Weight int }
	weightChecks struct{}
	labelChecks  struct{}
)

// addFailures records failures from a goroutine, as an async validator does.
func addFailures(v *validates.It, path string) *promise.Promise[any] {
	return promise.New(context.Background(), func(resolve func(any), _ func(error), _ func(func())) {
		for i := range 200 {
			v.Outcome().AddError(fmt.Sprintf("%s%d.Value", path, i), errors.New("bad"))
			v.Outcome().AddError("Shared.Value", errors.New(path))
		}
		resolve(nil)
	})
}

func (weightChecks) Check(v *validates.It, _ *Parcel) *promise.Promise[any] {
	return addFailures(v, "Weight")
}

func (labelChecks) Check(v *validates.It, _ *Parcel) *promise.Promise[any] {
	return addFailures(v, "Label")
}

func TestAsyncValidatorsShareAnOutcome(t *testing.T) {
	ctx, err := setup.New(validates.Feature()).
		Specs(&weightChecks{}, &labelChecks{}).
		Context()
	require.NoError(t, err)

	_, pending, err := validates.Constraints(ctx, &Parcel{})
	require.NoError(t, err)
	outcome, err := pending.Await()
	require.NoError(t, err)
	require.Len(t, outcome.Fields(), 401)
	require.Len(t, outcome.Path("Shared").FieldErrors("Value"), 400)
}
