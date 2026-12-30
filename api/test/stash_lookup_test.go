package test

import (
	"reflect"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests pin how a Stash answers lookups.

type (
	lookupThing  struct{ name string }
	lookupOther  struct{}
	lookupCmd    struct{ inspect func(miruken.Handler) }
	lookupRunner struct{}

	// stashSpy counts the Stash calls a global filter sees.
	stashSpy struct{ seen *int }
)

func (r *lookupRunner) Run(
	_ *handles.It, cmd *lookupCmd, ctx miruken.HandleContext,
) {
	cmd.inspect(ctx)
}

func (s stashSpy) Order() int { return miruken.FilterStage }

func (s stashSpy) Next(
	_ miruken.Filter, next miruken.Next,
	ctx miruken.HandleContext, _ miruken.FilterProvider,
) ([]any, *promise.Promise[[]any], error) {
	if _, ok := ctx.Handler.(*api.Stash); ok {
		*s.seen++
	}
	return next.Pipe()
}

func TestStashLookups(t *testing.T) {
	root, err := setup.New(api.Feature()).Specs(&lookupRunner{}).Context()
	require.NoError(t, err)

	// each runs inspect against the root Stash, a call's own, and one added
	// by the application.
	each := func(t *testing.T, inspect func(*testing.T, miruken.Handler)) {
		t.Helper()
		t.Run("root", func(t *testing.T) { inspect(t, root) })
		t.Run("added", func(t *testing.T) {
			inspect(t, miruken.AddHandlers(root, api.NewStash(false)))
		})
		t.Run("call", func(t *testing.T) {
			ran := false
			_, err := api.Post(root, &lookupCmd{func(h miruken.Handler) {
				ran = true
				inspect(t, h)
			}})
			require.NoError(t, err)
			require.True(t, ran)
		})
	}

	each(t, func(t *testing.T, h miruken.Handler) {
		t.Helper()
		_, _, ok, err := provides.Type[*lookupOther](h)
		assert.NoError(t, err)
		assert.False(t, ok, "a key it doesn't hold")

		_, _, ok, err = provides.Key[any](h, "missing")
		assert.NoError(t, err)
		assert.False(t, ok, "a string key it doesn't hold")

		stash, _, ok, err := provides.Type[*api.Stash](h)
		assert.NoError(t, err)
		assert.True(t, ok, "itself")
		assert.NotNil(t, stash)

		handler, _, ok, err := provides.Type[miruken.Handler](h)
		assert.NoError(t, err)
		assert.True(t, ok)
		assert.NotNil(t, handler)
		assert.NotContains(t, reflect.TypeOf(handler).String(), "Stash")

		require.NoError(t, api.StashPut(h, &lookupThing{"put"}))
		thing, _, ok, err := provides.Type[*lookupThing](h)
		assert.NoError(t, err)
		require.True(t, ok, "a key it holds")
		assert.Equal(t, "put", thing.name)

		_, _, ok, err = provides.Type[*lookupThing](h, "named")
		assert.NoError(t, err)
		assert.False(t, ok, "a constraint it doesn't meet")

		many, _, err := miruken.ResolveAll[*lookupThing](h)
		assert.NoError(t, err)
		assert.Len(t, many, 1)

		require.NoError(t, api.StashPutKey(h, "promised", promise.Resolve(1)))
		v, pv, ok, err := provides.Key[any](h, "promised")
		assert.NoError(t, err)
		assert.True(t, ok)
		if pv != nil {
			v, err = pv.Await()
			assert.NoError(t, err)
		}
		assert.Equal(t, 1, v)

		require.NoError(t, api.StashPutKey(h, "nil", nil))
		_, _, ok, _ = provides.Key[any](h, "nil")
		assert.False(t, ok, "a nil value")

		require.NoError(t, api.StashPutKey(h, "typed nil", (*lookupOther)(nil)))
		_, _, ok, _ = provides.Key[any](h, "typed nil")
		assert.False(t, ok, "a nil pointer")

		require.NoError(t, api.StashPutKey(h, "list", []int{1, 2}))
		list, _, ok, err := provides.Key[any](h, "list")
		assert.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, []int{1, 2}, list, "a slice is one value")

		require.NoError(t, api.StashDrop[*lookupThing](h))
		_, _, ok, err = provides.Type[*lookupThing](h)
		assert.NoError(t, err)
		assert.False(t, ok, "dropped")
	})

	t.Run("inferred handlers are still found", func(t *testing.T) {
		each(t, func(t *testing.T, h miruken.Handler) {
			t.Helper()
			ran := false
			_, err := miruken.Command(h, &lookupCmd{func(miruken.Handler) {
				ran = true
			}})
			assert.NoError(t, err)
			assert.True(t, ran)
		})
	})

	t.Run("global filters do not see lookups", func(t *testing.T) {
		each(t, func(t *testing.T, h miruken.Handler) {
			t.Helper()
			var seen int
			spied := miruken.BuildUp(h,
				miruken.UseFilters(stashSpy{&seen}))

			_, _, ok, err := provides.Type[*lookupOther](spied)
			assert.NoError(t, err)
			assert.False(t, ok)

			require.NoError(t, api.StashPut(spied, &lookupThing{"spied"}))
			seen = 0
			thing, _, ok, err := provides.Type[*lookupThing](spied)
			assert.NoError(t, err)
			require.True(t, ok)
			assert.Equal(t, "spied", thing.name)
			assert.Zero(t, seen)
		})
	})
}
