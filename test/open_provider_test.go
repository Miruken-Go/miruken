package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type (
	// opUnchecked answers every request without checking what was asked for.
	opUnchecked struct{}

	opWanted struct{}
)

func (*opUnchecked) Anything(_ *provides.It) any { return "unrelated" }

// A provider which answers with the wrong type is told so plainly.  The first
// request it spoils is the framework's own, for a context.Context.
func TestOpenProviderWrongType(t *testing.T) {
	assert.PanicsWithValue(t,
		"miruken: asked for *context.Context but a handler or provider "+
			"answered with string",
		func() {
			ctx, err := setup.New().Specs(&opUnchecked{}).Context()
			require.NoError(t, err)
			_, _, _, _ = miruken.Resolve[*opWanted](ctx)
		})
}
