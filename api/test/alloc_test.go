package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type (
	allocCmd     struct{}
	allocQuery   struct{}
	allocMissing struct{}
	allocHandler struct{}
)

func (h *allocHandler) Run(_ *handles.It, _ *allocCmd) {}

func (h *allocHandler) Ask(_ *handles.It, _ *allocQuery) int { return 1 }

// Allocation counts are exact from run to run, unlike times, so these fail
// when a main dispatch path gets costlier.  Lower a limit after improving one;
// raise it only on purpose.
func TestAllocationLimits(t *testing.T) {
	root, err := setup.New(api.Feature()).Specs(&allocHandler{}).Context()
	require.NoError(t, err)
	cmd, query := &allocCmd{}, &allocQuery{}

	for name, c := range map[string]struct {
		limit float64
		run   func()
	}{
		"command": {23, func() { _, _ = miruken.Command(root, cmd) }},
		"send":    {33, func() { _, _, _ = api.Send[int](root, query) }},
		"resolve": {10, func() {
			_, _, _, _ = miruken.Resolve[*allocHandler](root)
		}},
		"nothing to resolve": {4, func() {
			_, _, _, _ = provides.Type[*allocMissing](root)
		}},
	} {
		assert.LessOrEqual(t, testing.AllocsPerRun(200, c.run), c.limit, name)
	}
}
