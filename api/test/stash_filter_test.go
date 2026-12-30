package test

import (
	"testing"

	"github.com/go-logr/logr"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/logs"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/miruken-go/miruken/v2/validates"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Logging and validation install global filters which only apply to commands,
// so they must not make a lookup the Stash cannot answer much more costly.
func TestStashSkipsMissesWithCommonFeatures(t *testing.T) {
	allocations := func(features ...setup.Feature) float64 {
		h, err := setup.New(features...).Context()
		require.NoError(t, err)
		return testing.AllocsPerRun(100, func() {
			_, _, _, _ = provides.Type[*lookupOther](h)
		})
	}

	bare := allocations(api.Feature())
	common := allocations(api.Feature(),
		logs.Feature(logr.Discard()), validates.Feature())

	// Gathering the global filters costs a few allocations.  Calling the
	// Stash through them costs far more.
	assert.LessOrEqual(t, common, bare+6)
}
