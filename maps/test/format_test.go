package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2/maps"
	"github.com/stretchr/testify/require"
)

func TestEmptyFormatNames(t *testing.T) {
	for _, format := range []string{"", "/", "//"} {
		require.PanicsWithError(t, maps.ErrEmptyFormatIdentifier.Error(),
			func() { maps.To(format, nil) }, "format %q", format)
	}
}
