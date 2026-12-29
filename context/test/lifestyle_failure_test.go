package test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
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

// FallbackService has a Scoped provider that always fails and a second
// provider that succeeds.
type (
	FallbackService  struct{ from string }
	FailingScoped    struct{}
	FallbackProvider struct{}
)

func (*FailingScoped) Provide(
	_ *struct {
		provides.It
		context.Scoped
	},
) (*FallbackService, error) {
	return nil, errors.New("scoped boom")
}

func (*FallbackProvider) Provide(_ *provides.It) *FallbackService {
	return &FallbackService{"fallback"}
}

func TestScopedFailureLetsAnotherProviderAnswer(t *testing.T) {
	ctx, err := setup.New().Specs(&FailingScoped{}, &FallbackProvider{}).Context()
	require.NoError(t, err)

	got, _, ok, err := miruken.Resolve[*FallbackService](ctx)

	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "fallback", got.from)
}

// A failed Scoped construction means "not provided", not an error.
func TestScopedFailureIsNotProvidedThenRetried(t *testing.T) {
	flakyScopedCalls.Store(0)
	ctx, err := setup.New().Specs(&FlakyScoped{}).Context()
	require.NoError(t, err)

	_, _, ok, err := miruken.Resolve[*FlakyScoped](ctx)
	require.NoError(t, err)
	require.False(t, ok)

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
