package test

import (
	"reflect"
	"sync"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type (
	CovarOne   struct{ _ int }
	CovarTwo   struct{ _ int }
	CovarThree struct{ _ int }

	Marked interface{ Marker() }

	// CovarSingles provides singletons of whatever type is asked for.
	CovarSingles struct{}
)

func (*CovarOne) Marker() {}

func (*CovarSingles) Provide(
	_ *struct{ provides.Single }, it *provides.It,
) any {
	switch it.Key() {
	case reflect.TypeFor[*CovarOne]():
		return &CovarOne{}
	case reflect.TypeFor[*CovarTwo]():
		return &CovarTwo{}
	case reflect.TypeFor[*CovarThree]():
		return &CovarThree{}
	}
	return nil
}

// resolveConcurrently resolves T from a goroutine other than the test's.
func resolveConcurrently[T any](t *testing.T, ctx miruken.Handler) {
	t.Helper()
	_, _, ok, err := miruken.Resolve[T](ctx)
	assert.NoError(t, err)
	assert.True(t, ok)
}

// Run with -race.  Resolving different keys of a covariant Single
// concurrently must not race between constructing one instance and
// searching the existing instances for another key.
func TestCovariantSingleConcurrentKeys(t *testing.T) {
	for range 50 {
		ctx, err := setup.New().Specs(&CovarSingles{}).Context()
		require.NoError(t, err)

		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() { resolveConcurrently[*CovarOne](t, ctx) })
			wg.Go(func() { resolveConcurrently[*CovarTwo](t, ctx) })
			wg.Go(func() { resolveConcurrently[*CovarThree](t, ctx) })
		}
		wg.Wait()
	}
}

// Filing one instance under a second key must keep every other singleton.
func TestCovariantSingleAliasKeepsOtherKeys(t *testing.T) {
	for range 50 {
		ctx, err := setup.New().Specs(&CovarSingles{}).Context()
		require.NoError(t, err)

		one, _, _, err := miruken.Resolve[*CovarOne](ctx)
		require.NoError(t, err)
		two, _, _, err := miruken.Resolve[*CovarTwo](ctx)
		require.NoError(t, err)
		three, _, _, err := miruken.Resolve[*CovarThree](ctx)
		require.NoError(t, err)

		marked, _, _, err := miruken.Resolve[Marked](ctx)
		require.NoError(t, err)
		require.Same(t, one, marked)

		twoAgain, _, _, err := miruken.Resolve[*CovarTwo](ctx)
		require.NoError(t, err)
		require.Same(t, two, twoAgain)
		threeAgain, _, _, err := miruken.Resolve[*CovarThree](ctx)
		require.NoError(t, err)
		require.Same(t, three, threeAgain)
	}
}
