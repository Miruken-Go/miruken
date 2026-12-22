package test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/miruken-go/miruken"
	"github.com/miruken-go/miruken/context"
	"github.com/miruken-go/miruken/provides"
	"github.com/miruken-go/miruken/setup"
	"github.com/stretchr/testify/require"
)

// FlakyScoped is a Scoped whose constructor fails on its first call.
type FlakyScoped struct{}

var flakyScopedCalls atomic.Int32

func (*FlakyScoped) Constructor(
	_ *struct {
		provides.It
		context.Scoped
	},
) error {
	if flakyScopedCalls.Add(1) == 1 {
		return errors.New("scoped boom")
	}
	return nil
}

func TestScopedFailureIsReportedThenRetried(t *testing.T) {
	flakyScopedCalls.Store(0)
	ctx, err := setup.New().Specs(&FlakyScoped{}).Context()
	require.NoError(t, err)

	_, _, _, err = miruken.Resolve[*FlakyScoped](ctx)
	require.ErrorContains(t, err, "scoped boom")

	first, _, ok, err := miruken.Resolve[*FlakyScoped](ctx)
	require.NoError(t, err)
	require.True(t, ok)
	second, _, _, err := miruken.Resolve[*FlakyScoped](ctx)
	require.NoError(t, err)
	require.Same(t, first, second, "a successful scoped instance is cached per context")
	require.EqualValues(t, 2, flakyScopedCalls.Load())
}

func TestScopedConcurrentFailureCreatesOnce(t *testing.T) {
	flakyScopedCalls.Store(0)
	ctx, err := setup.New().Specs(&FlakyScoped{}).Context()
	require.NoError(t, err)

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		instances = map[*FlakyScoped]struct{}{}
	)
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, _, ok, err := miruken.Resolve[*FlakyScoped](ctx); err == nil && ok {
				mu.Lock()
				instances[v] = struct{}{}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	require.Len(t, instances, 1)
	require.EqualValues(t, 2, flakyScopedCalls.Load())
}
