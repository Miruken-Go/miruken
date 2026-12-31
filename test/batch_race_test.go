package test

import (
	"sync"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/stretchr/testify/require"
)

func TestConcurrentCallersShareABatcher(t *testing.T) {
	for range 50 {
		inBatch(t, func(batch miruken.Handler) {
			found := make([]*SmsBatcher, 8)
			var wait sync.WaitGroup
			for i := range found {
				wait.Go(func() { found[i] = miruken.GetBatch[*SmsBatcher](batch) })
			}
			wait.Wait()
			for _, other := range found {
				require.Same(t, found[0], other)
			}
		})
	}
}
