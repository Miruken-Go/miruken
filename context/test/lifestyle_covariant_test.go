package test

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
)

type (
	Session interface{ SessionMarker() }

	UserSession struct{ context.ContextualBase }
	ScopedOne   struct{ _ int }
	ScopedTwo   struct{ _ int }

	// CovarScopes provides scoped instances of whatever type is asked for.
	CovarScopes struct{}
)

func (*UserSession) SessionMarker() {}

func (s *UserSession) SetContext(ctx *context.Context) {
	s.ChangeContext(s, ctx)
}

func (*CovarScopes) Provide(
	_ *struct{ context.Scoped }, it *provides.It,
) (any, error) {
	switch it.Key() {
	case reflect.TypeFor[*UserSession](), reflect.TypeFor[Session]():
		return &UserSession{}, nil
	case reflect.TypeFor[*ScopedOne]():
		return &ScopedOne{}, nil
	case reflect.TypeFor[*ScopedTwo]():
		return &ScopedTwo{}, nil
	}
	return nil, errors.New("cannot provide")
}

// resolveConcurrently resolves T from a goroutine other than the test's.
func resolveConcurrently[T any](t *testing.T, ctx miruken.Handler) {
	t.Helper()
	_, _, ok, err := miruken.Resolve[T](ctx)
	assert.NoError(t, err)
	assert.True(t, ok)
}

// Run with -race.
func TestCovariantScopedConcurrentKeys(t *testing.T) {
	for range 50 {
		ctx, err := setup.New().Specs(&CovarScopes{}).Context()
		require.NoError(t, err)

		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() { resolveConcurrently[*ScopedOne](t, ctx) })
			wg.Go(func() { resolveConcurrently[*ScopedTwo](t, ctx) })
			wg.Go(func() { resolveConcurrently[*UserSession](t, ctx) })
		}
		wg.Wait()
	}
}

// Detaching one instance must not trip over keys whose construction failed.
func TestCovariantScopedDetachAfterUnprovidedKey(t *testing.T) {
	ctx, err := setup.New().Specs(&CovarScopes{}).Context()
	require.NoError(t, err)

	for i := range 32 {
		_, _, ok, missingErr := miruken.ResolveKey[any](ctx, fmt.Sprintf("missing-%d", i))
		require.NoError(t, missingErr)
		require.False(t, ok, "a failed construction is not provided")
	}
	session, _, ok, err := miruken.Resolve[*UserSession](ctx)
	require.NoError(t, err)
	require.True(t, ok)

	require.NotPanics(t, func() { session.SetContext(nil) })
}

// An instance detached from its context must not be handed out again, under
// any of the keys that resolved to it.
func TestCovariantScopedDetachForgetsEveryKey(t *testing.T) {
	ctx, err := setup.New().Specs(&CovarScopes{}).Context()
	require.NoError(t, err)

	session, _, _, err := miruken.Resolve[*UserSession](ctx)
	require.NoError(t, err)
	// Resolving all also asks the provider, which files the same instance
	// under the interface key.
	all, _, err := miruken.ResolveAll[Session](ctx)
	require.NoError(t, err)
	require.NotEmpty(t, all)
	for _, s := range all {
		require.Same(t, session, s, "both keys share the instance")
	}

	session.SetContext(nil)

	again, _, _, err := miruken.Resolve[*UserSession](ctx)
	require.NoError(t, err)
	require.NotSame(t, session, again)
	allAgain, _, err := miruken.ResolveAll[Session](ctx)
	require.NoError(t, err)
	for _, s := range allAgain {
		require.NotSame(t, session, s)
	}
}
