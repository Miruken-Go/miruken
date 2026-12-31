package test

import (
	"sync"
	"testing"

	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

type stashed struct{ n int }

// Requests share the stash installed by api.Feature.
func TestStashTakesConcurrentUse(t *testing.T) {
	ctx, err := setup.New(api.Feature()).Context()
	require.NoError(t, err)

	var wait sync.WaitGroup
	for i := range 16 {
		wait.Go(func() {
			for range 100 {
				require.NoError(t, api.StashPut(ctx, &stashed{i}))
				api.StashGet[*stashed](ctx)
				_, _, _, _ = provides.Type[*stashed](ctx)
				require.NoError(t, api.StashPutKey(ctx, i, i))
				val, ok := api.StashGetKey(ctx, i)
				require.True(t, ok)
				require.Equal(t, i, val)
			}
		})
	}
	wait.Wait()
}
