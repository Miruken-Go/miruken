package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/creates"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

// Each factory gives the type id "test.Shape" its own Go type.
type (
	circle struct{}
	square struct{}

	circleFactory struct{}
	squareFactory struct{}
)

func (*circleFactory) New(
	_ *struct {
		creates.It `key:"test.Shape"`
	},
) *circle {
	return &circle{}
}

func (*squareFactory) New(
	_ *struct {
		creates.It `key:"test.Shape"`
	},
) *square {
	return &square{}
}

func TestPolymorphicTypesBelongToTheirSetup(t *testing.T) {
	circles, err := setup.New().
		Specs(&api.GoPolymorphism{}, &circleFactory{}).
		Context()
	require.NoError(t, err)
	squares, err := setup.New().
		Specs(&api.GoPolymorphism{}, &squareFactory{}).
		Context()
	require.NoError(t, err)

	for range 2 {
		shape, _, err := creates.Key[any](circles, "*test.Shape")
		require.NoError(t, err)
		require.IsType(t, &circle{}, shape)

		shape, _, err = creates.Key[any](squares, "*test.Shape")
		require.NoError(t, err)
		require.IsType(t, &square{}, shape)
	}
}
