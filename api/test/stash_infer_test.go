package test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
)

type (
	stashItem     struct{ from string }
	stashSupplier struct{}
)

var suppliedStash *api.Stash

func (*stashSupplier) Supply(_ *provides.It) *api.Stash {
	return suppliedStash
}

// A Stash only answers from the chain it is in.  It is not inferred, so one
// supplied by a provider is not consulted for other types.
func TestStashIsNotInferred(t *testing.T) {
	handler, err := setup.New(api.Feature()).Specs(&stashSupplier{}).Context()
	require.NoError(t, err)

	stash, _, ok, err := provides.Type[*api.Stash](api.NewStash(true))
	require.NoError(t, err)
	require.True(t, ok)
	suppliedStash = stash
	item := &stashItem{"supplied"}
	chain := miruken.AddHandlers(handler, suppliedStash)
	require.NoError(t, api.StashPut(chain, item))

	got, _, ok, err := miruken.Resolve[*stashItem](chain)
	require.NoError(t, err)
	require.True(t, ok)
	require.Same(t, item, got)

	_, _, ok, err = miruken.Resolve[*stashItem](handler)
	require.NoError(t, err)
	require.False(t, ok)
}
