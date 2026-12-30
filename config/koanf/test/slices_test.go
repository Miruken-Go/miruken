package test

import (
	"testing"

	"github.com/miruken-go/miruken/config/koanf/v2"
	"github.com/stretchr/testify/require"
)

func TestConvertSlices(t *testing.T) {
	slice, ok := koanf.ConvertSlices(map[string]any{"1": "b", "0": "a"})
	require.True(t, ok)
	require.Equal(t, []any{"a", "b"}, slice)

	nested := map[string]any{"list": map[string]any{"0": "a"}, "name": "x"}
	_, ok = koanf.ConvertSlices(nested)
	require.False(t, ok)
	require.Equal(t, []any{"a"}, nested["list"])

	// Map order is random, so repeat to meet each order.
	for range 100 {
		_, ok = koanf.ConvertSlices(map[string]any{"name": "x", "0": "a"})
		require.False(t, ok, "a named key would be lost")
		_, ok = koanf.ConvertSlices(map[string]any{"-1": "x", "0": "a"})
		require.False(t, ok, "a negative key is not an index")
	}
}
