package test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/config"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
)

type (
	settings     struct{ Name string }
	unrelated    struct{}
	stubProvider struct{}
	factorySpy   struct{}
)

var factoryLookups int

func (stubProvider) Unmarshal(_ string, _ bool, out any) error {
	s, ok := out.(*settings)
	if !ok {
		return fmt.Errorf("unexpected target %T", out)
	}
	s.Name = "stub"
	return nil
}

func (*factorySpy) Supply(_ *provides.It) *config.Factory {
	factoryLookups++
	return nil
}

func TestFactoryIsNotInferred(t *testing.T) {
	handler, err := setup.New(config.Feature(stubProvider{})).
		Specs(&factorySpy{}).
		Context()
	require.NoError(t, err)
	factoryLookups = 0

	_, _, ok, err := miruken.Resolve[*unrelated](handler)
	require.NoError(t, err)
	require.False(t, ok)
	require.Zero(t, factoryLookups)

	got, _, ok, err := miruken.Resolve[*settings](handler, &config.Load{})
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "stub", got.Name)
}
