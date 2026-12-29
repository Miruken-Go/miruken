package test

import (
	"slices"
	"testing"

	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

type (
	guardOne interface{ hit(string) }
	guardTwo interface{ hit(string) }

	guardCmd struct{ hits []string }

	guardA struct{}
	guardB struct{}
	guardC struct{}
)

func (c *guardCmd) hit(s string) { c.hits = append(c.hits, s) }

// guardA is matched through two different keys (guardOne and guardTwo),
// producing two inferred bindings for the same handler type.
func (*guardA) One(_ *handles.It, c guardOne)     { c.hit("A1") }
func (*guardA) Two(_ *handles.It, c guardTwo)     { c.hit("A2") }
func (*guardB) Handle(_ *handles.It, c *guardCmd) { c.hit("B") }
func (*guardC) Handle(_ *handles.It, c guardOne)  { c.hit("C") }

// TestInferenceGuardDispatchesEachHandlerOnce verifies that inference
// resolves each handler type once even when several of its bindings match
// the callback, and that distinct handler types are all still reached.
func TestInferenceGuardDispatchesEachHandlerOnce(t *testing.T) {
	handler, _ := setup.New().
		Specs(&guardA{}, &guardB{}, &guardC{}).
		Context()
	cmd := new(guardCmd)
	result := handler.Handle(cmd, true, nil)
	require.False(t, result.IsError())
	require.True(t, result.Handled())
	slices.Sort(cmd.hits)
	require.Equal(t, []string{"A1", "A2", "B", "C"}, cmd.hits)
}

// TestInferenceGuardFirstHandlerDispatchedOnce covers the case where the
// only inferred handler type matches through two keys.
func TestInferenceGuardFirstHandlerDispatchedOnce(t *testing.T) {
	handler, _ := setup.New().Specs(&guardA{}).Context()
	cmd := new(guardCmd)
	result := handler.Handle(cmd, true, nil)
	require.True(t, result.Handled())
	slices.Sort(cmd.hits)
	require.Equal(t, []string{"A1", "A2"}, cmd.hits)
}
