package test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

// FlakySingle is a Single whose constructor fails on its first call.
type FlakySingle struct{}

var flakySingleCalls atomic.Int32

func (*FlakySingle) Constructor(
	_ *struct {
		provides.It
		provides.Single
	},
) error {
	if flakySingleCalls.Add(1) == 1 {
		return errors.New("single boom")
	}
	return nil
}

func TestSingleFailureIsReportedThenRetried(t *testing.T) {
	flakySingleCalls.Store(0)
	ctx, err := setup.New().Specs(&FlakySingle{}).Context()
	require.NoError(t, err)

	_, _, _, err = miruken.Resolve[*FlakySingle](ctx)
	require.ErrorContains(t, err, "single boom")

	first, _, ok, err := miruken.Resolve[*FlakySingle](ctx)
	require.NoError(t, err)
	require.True(t, ok)
	second, _, _, err := miruken.Resolve[*FlakySingle](ctx)
	require.NoError(t, err)
	require.Same(t, first, second, "a successful single is cached")
	require.EqualValues(t, 2, flakySingleCalls.Load())
}

// Concurrent resolves must not race and must construct exactly one
// successful instance even when the first construction fails.
func TestSingleConcurrentFailureCreatesOnce(t *testing.T) {
	flakySingleCalls.Store(0)
	ctx, err := setup.New().Specs(&FlakySingle{}).Context()
	require.NoError(t, err)

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		instances = map[*FlakySingle]struct{}{}
	)
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, _, ok, err := miruken.Resolve[*FlakySingle](ctx); err == nil && ok {
				mu.Lock()
				instances[v] = struct{}{}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	require.Len(t, instances, 1)
	require.EqualValues(t, 2, flakySingleCalls.Load())
}
