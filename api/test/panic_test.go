package test

import (
	"runtime"
	"testing"

	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type (
	panicCmd     struct{ value bool }
	panicHandler struct{}
)

func (h *panicHandler) Run(_ *handles.It, cmd *panicCmd) {
	if cmd.value {
		panic("boom")
	}
	var missing *panicCmd
	_ = missing.value
}

// A caller in process still sees what panicked.
func TestPanicsAreReturnedAsErrors(t *testing.T) {
	root, err := setup.New(api.Feature()).Specs(&panicHandler{}).Context()
	require.NoError(t, err)

	_, err = api.Post(root, &panicCmd{true})
	require.EqualError(t, err, "post: panic: boom")

	_, err = api.Post(root, &panicCmd{false})
	require.ErrorContains(t, err, "nil pointer dereference")
	var re runtime.Error
	assert.ErrorAs(t, err, &re)
}
