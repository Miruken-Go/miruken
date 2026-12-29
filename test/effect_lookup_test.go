package test

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken/v2"
)

// Tests for discovering the dynamic Apply method of an effect.
// The answer for a type, including "not an effect", is found once.

type (
	lookupPlain      struct{ n int }
	lookupRequired   struct{ n int }
	lookupDynamic    struct{ applied *int }
	lookupConcurrent struct{ n int }
)

func (e *lookupDynamic) Apply(miruken.HandleContext) { *e.applied++ }

func TestEffectLookupRemembersNonEffects(t *testing.T) {
	var value any = &lookupPlain{}

	allocs := testing.AllocsPerRun(100, func() {
		if effect, err := miruken.MakeEffect(value, false); effect != nil || err != nil {
			t.Fatal(effect, err)
		}
	})

	require.Zero(t, allocs)
}

func TestEffectLookupStillRequiresAfterNonEffectIsKnown(t *testing.T) {
	value := &lookupRequired{}

	effect, err := miruken.MakeEffect(value, false)
	require.NoError(t, err)
	require.Nil(t, effect)

	for range 2 {
		effect, err = miruken.MakeEffect(value, true)
		require.ErrorContains(t, err, `no compatible "Apply" method`)
		require.Nil(t, effect)
	}
}

func TestEffectLookupReusesDiscoveredMethod(t *testing.T) {
	applied := 0
	var value any = &lookupDynamic{&applied}

	for range 2 {
		effect, err := miruken.MakeEffect(value, true)
		require.NoError(t, err)
		_, err = effect.Apply(miruken.HandleContext{})
		require.NoError(t, err)
	}
	require.Equal(t, 2, applied)

	// Only the adapter binding the value to its method is created.
	allocs := testing.AllocsPerRun(100, func() {
		if effect, err := miruken.MakeEffect(value, false); effect == nil || err != nil {
			t.Fatal(effect, err)
		}
	})
	require.LessOrEqual(t, allocs, 1.0)
}

func TestEffectLookupIsSafeConcurrently(t *testing.T) {
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				plain, err := miruken.MakeEffect(&lookupConcurrent{}, false)
				if plain != nil || err != nil {
					t.Error(plain, err)
				}
				applied := 0
				dynamic, err := miruken.MakeEffect(&lookupDynamic{&applied}, false)
				if dynamic == nil || err != nil {
					t.Error(dynamic, err)
				}
			}
		})
	}
	wg.Wait()
}
