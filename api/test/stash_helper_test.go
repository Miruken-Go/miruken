package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func stashRoot(t *testing.T) miruken.Handler {
	t.Helper()
	root, err := setup.New(api.Feature()).Context()
	require.NoError(t, err)
	return root
}

func TestStashGetOrPut(t *testing.T) {
	h := stashRoot(t)

	first := &lookupThing{"first"}
	got, err := api.StashGetOrPut(h, first)
	require.NoError(t, err)
	assert.Same(t, first, got)
	got, err = api.StashGetOrPut(h, &lookupThing{"second"})
	require.NoError(t, err)
	assert.Same(t, first, got, "kept")

	v, err := api.StashGetOrPutKey(h, "k", 1)
	require.NoError(t, err)
	assert.Equal(t, 1, v)
	v, err = api.StashGetOrPutKey(h, "k", 2)
	require.NoError(t, err)
	assert.Equal(t, 1, v, "kept")

	require.NoError(t, api.StashDropKey(h, "k"))
	_, ok := api.StashGetKey(h, "k")
	assert.False(t, ok)
}

func TestStashGetOrPutFunc(t *testing.T) {
	h := stashRoot(t)
	calls := 0
	now := func() (*lookupOther, *promise.Promise[*lookupOther]) {
		calls++
		return &lookupOther{}, nil
	}
	a, _, err := api.StashGetOrPutFunc(h, now)
	require.NoError(t, err)
	b, _, err := api.StashGetOrPutFunc(h, now)
	require.NoError(t, err)
	assert.Same(t, a, b)
	assert.Equal(t, 1, calls)

	later := func() (*lookupThing, *promise.Promise[*lookupThing]) {
		return nil, promise.Resolve(&lookupThing{"later"})
	}
	_, pending, err := api.StashGetOrPutFunc(h, later)
	require.NoError(t, err)
	require.NotNil(t, pending)
	thing, err := pending.Await()
	require.NoError(t, err)
	stored, ok := api.StashGet[*lookupThing](h)
	require.True(t, ok)
	assert.Same(t, thing, stored)

	_, pv, err := api.StashGetOrPutKeyFunc(h, "k",
		func() (any, *promise.Promise[any]) {
			return nil, promise.Resolve[any]("async")
		})
	require.NoError(t, err)
	_, err = pv.Await()
	require.NoError(t, err)
	v, _, err := api.StashGetOrPutKeyFunc(h, "k",
		func() (any, *promise.Promise[any]) {
			t.Error("already held")
			return nil, nil
		})
	require.NoError(t, err)
	assert.Equal(t, "async", v)
}

func TestStashArguments(t *testing.T) {
	h := stashRoot(t)
	assert.Panics(t, func() { api.StashGetKey(nil, "k") })
	assert.Panics(t, func() { api.StashGetKey(h, nil) })
	assert.Panics(t, func() { _ = api.StashPutKey(h, nil, 1) })
	assert.Panics(t, func() { _ = api.StashDropKey(nil, "k") })
	assert.Panics(t, func() { _, _, _ = api.StashGetOrPutFunc[int](h, nil) })
	assert.Panics(t, func() { _, _, _ = api.StashGetOrPutKeyFunc(h, "k", nil) })

	bare, err := setup.New().Context()
	require.NoError(t, err)
	var unhandled *miruken.NotHandledError
	assert.ErrorAs(t, api.StashPutKey(bare, "k", 1), &unhandled)
	assert.ErrorAs(t, api.StashDropKey(bare, "k"), &unhandled)
}
