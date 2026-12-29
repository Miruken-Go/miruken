package test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/setup"
)

type inferredAnyCmd struct{ calls int }

func countInferredAny(_ *handles.It, callback any) {
	if cmd, ok := callback.(*inferredAnyCmd); ok {
		cmd.calls++
	}
}

// An `any` function handler is linked into inference once, so a greedy
// dispatch reaches it once.
func TestInferredAnyFunctionRunsOnce(t *testing.T) {
	ctx, err := setup.New().Specs(countInferredAny).Context()
	require.NoError(t, err)
	cmd := &inferredAnyCmd{}

	_, err = miruken.CommandAll(ctx, cmd)

	require.NoError(t, err)
	require.Equal(t, 1, cmd.calls)
}
