package test

import (
	"context"
	"sync"
	"testing"

	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

// Callers who miss together must all receive the one value that is kept.
func TestStashGetOrPutGivesEveryCallerTheSameValue(t *testing.T) {
	ctx, err := setup.New(api.Feature()).Context()
	require.NoError(t, err)

	const callers = 8
	for name, getOrPut := range map[string]func(key, val int) any{
		"Key": func(key, val int) any {
			v, err := api.StashGetOrPutKey(ctx, key, val)
			require.NoError(t, err)
			return v
		},
		"KeyFunc": func(key, val int) any {
			v, _, err := api.StashGetOrPutKeyFunc(ctx, key,
				func() (any, *promise.Promise[any]) { return val, nil })
			require.NoError(t, err)
			return v
		},
		"KeyFuncAsync": func(key, val int) any {
			_, pending, err := api.StashGetOrPutKeyFunc(ctx, key,
				func() (any, *promise.Promise[any]) {
					return nil, promise.New(context.Background(),
						func(resolve func(any), _ func(error), _ func(func())) { resolve(val) })
				})
			require.NoError(t, err)
			if pending == nil { // already stored by another caller
				v, _ := api.StashGetKey(ctx, key)
				return v
			}
			v, err := pending.Await()
			require.NoError(t, err)
			return v
		},
	} {
		t.Run(name, func(t *testing.T) {
			for round := range 200 {
				key := len(name)*1000 + round
				got := make([]any, callers)
				var wait sync.WaitGroup
				for i := range got {
					wait.Go(func() { got[i] = getOrPut(key, i) })
				}
				wait.Wait()
				kept, _ := api.StashGetKey(ctx, key)
				for _, v := range got {
					require.Equal(t, kept, v)
				}
			}
		})
	}

	t.Run("Typed", func(t *testing.T) {
		type item struct{ n int }
		got := make([]*item, callers)
		var wait sync.WaitGroup
		for i := range got {
			wait.Go(func() {
				var err error
				if i%2 == 0 {
					got[i], err = api.StashGetOrPut(ctx, &item{i})
				} else {
					got[i], _, err = api.StashGetOrPutFunc(ctx,
						func() (*item, *promise.Promise[*item]) { return &item{i}, nil })
				}
				require.NoError(t, err)
			})
		}
		wait.Wait()
		for _, v := range got {
			require.Same(t, got[0], v)
		}
	})
}
