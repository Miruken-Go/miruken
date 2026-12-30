package test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/miruken-go/miruken/v2/promise"
	"github.com/stretchr/testify/assert"
)

func never(ctx context.Context) *promise.Promise[int] {
	return promise.New(ctx, func(func(int), func(error), func(func())) {})
}

func TestOnCancel(t *testing.T) {
	t.Run("runs when registered before cancel", func(t *testing.T) {
		var runs atomic.Int32
		p := never(context.Background()).OnCancel(func() { runs.Add(1) })
		p.Cancel()
		p.Cancel()
		assert.Equal(t, int32(1), runs.Load())
	})

	t.Run("runs when registered after cancel", func(t *testing.T) {
		var runs atomic.Int32
		p := never(context.Background())
		p.Cancel()
		p.OnCancel(func() { runs.Add(1) })
		assert.Equal(t, int32(1), runs.Load())
	})

	t.Run("does not run for a resolved promise", func(t *testing.T) {
		p := promise.New(context.Background(), func(resolve func(int), _ func(error), _ func(func())) {
			resolve(1)
		})
		_, _ = p.Await()
		p.Cancel()
		p.OnCancel(func() { assert.Fail(t, "resolved, not canceled") })
	})

	t.Run("runs once when registration races cancel", func(t *testing.T) {
		for range 2000 {
			var runs atomic.Int32
			var wg sync.WaitGroup
			p := never(context.Background())
			wg.Go(func() { p.OnCancel(func() { runs.Add(1) }) })
			wg.Go(p.Cancel)
			wg.Wait()
			assert.Equal(t, int32(1), runs.Load())
		}
	})
}
