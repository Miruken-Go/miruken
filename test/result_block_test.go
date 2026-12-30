package test

import (
	"errors"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/stretchr/testify/require"
)

func TestOrBlockAndAndBlock(t *testing.T) {
	boom := errors.New("boom")
	results := []miruken.HandleResult{
		miruken.Handled, miruken.HandledAndStop,
		miruken.NotHandled, miruken.NotHandledAndStop,
		miruken.Handled.WithError(boom), miruken.NotHandled.WithError(boom),
	}
	unused := func() miruken.HandleResult {
		t.Fatal("the block is not needed")
		return miruken.NotHandled
	}
	for _, first := range results {
		if first.Handled() {
			require.Equal(t, first, first.OrBlock(unused), "%v", first)
		} else {
			require.Equal(t, first, first.AndBlock(unused), "%v", first)
		}
		for _, second := range results {
			block := func() miruken.HandleResult { return second }
			if !first.Handled() {
				require.Equal(t, first.Or(second), first.OrBlock(block))
			} else {
				require.Equal(t, first.And(second), first.AndBlock(block))
			}
		}
	}
}
