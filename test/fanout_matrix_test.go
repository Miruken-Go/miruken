package test

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Publishing and resolving many gather every answer, however each is produced.

type (
	foAnswer string

	// foStep says how one of three handlers answers.
	foStep struct{ async, fails bool }

	foEvent struct {
		steps [3]foStep
		ran   atomic.Int32
	}

	foFirst  struct{}
	foSecond struct{}
	foThird  struct{}

	foSyncFirst   struct{}
	foSyncSecond  struct{}
	foSyncThird   struct{}
	foAsyncFirst  struct{}
	foAsyncSecond struct{}
	foAsyncThird  struct{}
)

var errFo = errors.New("fan-out failed")

func foRun(e *foEvent, i int) any {
	step := e.steps[i]
	run := func() {
		e.ran.Add(1)
		if step.fails {
			panic(errFo)
		}
	}
	if step.async {
		return promise.Then(promise.Resolve(0), func(int) any {
			run()
			return nil
		})
	}
	e.ran.Add(1)
	if step.fails {
		return errFo
	}
	return nil
}

func (h *foFirst) On(_ *handles.It, e *foEvent) any  { return foRun(e, 0) }
func (h *foSecond) On(_ *handles.It, e *foEvent) any { return foRun(e, 1) }
func (h *foThird) On(_ *handles.It, e *foEvent) any  { return foRun(e, 2) }

func foLater(answer foAnswer) *promise.Promise[foAnswer] {
	return promise.Then(promise.Resolve(0), func(int) foAnswer { return answer })
}

func (*foSyncFirst) Answer(_ *provides.It) foAnswer { return "a" }

func (*foAsyncFirst) Answer(_ *provides.It) *promise.Promise[foAnswer] {
	return foLater("a")
}

func (*foSyncSecond) Answer(_ *provides.It) foAnswer { return "b" }

func (*foAsyncSecond) Answer(_ *provides.It) *promise.Promise[foAnswer] {
	return foLater("b")
}

func (*foSyncThird) Answer(_ *provides.It) foAnswer { return "c" }

func (*foAsyncThird) Answer(_ *provides.It) *promise.Promise[foAnswer] {
	return foLater("c")
}

func TestPublishMatrix(t *testing.T) {
	ctx, err := setup.New().
		Specs(&foFirst{}, &foSecond{}, &foThird{}).
		Context()
	require.NoError(t, err)

	// Each of three handlers is sync or async, and may fail.
	for bits := range 64 {
		var e foEvent
		var asyncFails, anyFails bool
		for i := range e.steps {
			step := foStep{bits&(1<<i) != 0, bits&(8<<i) != 0}
			e.steps[i] = step
			anyFails = anyFails || step.fails
			asyncFails = asyncFails || step.fails && step.async
		}
		pv, err := api.Publish(ctx, &e)
		if err == nil && pv != nil {
			_, err = pv.Await()
		}
		if anyFails {
			assert.ErrorIs(t, err, errFo, "%+v", e.steps)
		} else {
			assert.NoError(t, err, "%+v", e.steps)
			assert.EqualValues(t, 3, e.ran.Load(), "%+v", e.steps)
		}
	}
}

func TestResolveAllMatrix(t *testing.T) {
	providers := [3][2]any{
		{&foSyncFirst{}, &foAsyncFirst{}},
		{&foSyncSecond{}, &foAsyncSecond{}},
		{&foSyncThird{}, &foAsyncThird{}},
	}
	for bits := range 8 {
		ctx, err := setup.New().Specs(
			providers[0][bits&1],
			providers[1][bits>>1&1],
			providers[2][bits>>2&1],
		).Context()
		require.NoError(t, err)
		answers, pr, err := provides.All[foAnswer](ctx)
		require.NoError(t, err, "%03b", bits)
		if pr != nil {
			answers, err = pr.Await()
			require.NoError(t, err, "%03b", bits)
		}
		slices.Sort(answers)
		assert.Equal(t, []foAnswer{"a", "b", "c"}, answers, "%03b", bits)
	}
}
