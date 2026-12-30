package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Which handler method answered one callback does not decide which are tried
// for the next.

type (
	// Neither interface is more specific than the other.
	diChoice interface{ Choose() int }
	diOther  interface{ Other() }

	diMessage struct {
		choose int
		by     []string
	}

	diChooser struct{}
)

func (m *diMessage) Choose() int { return m.choose }
func (m *diMessage) Other()      {}

func (*diChooser) First(_ *handles.It, c diChoice) miruken.HandleResult {
	m := c.(*diMessage)
	if m.choose != 1 {
		return miruken.NotHandled
	}
	m.by = append(m.by, "first")
	return miruken.Handled
}

func (*diChooser) Second(_ *handles.It, c diOther) {
	m := c.(*diMessage)
	m.by = append(m.by, "second")
}

func TestDispatchDoesNotSkipBindings(t *testing.T) {
	// Each order of the same two messages.
	for _, order := range [][]int{{1, 2, 1}, {2, 1, 2}} {
		ctx, err := setup.New().Specs(&diChooser{}).Context()
		require.NoError(t, err)
		for _, choose := range order {
			m := &diMessage{choose: choose}
			_, err := miruken.Command(ctx, m)
			require.NoError(t, err)
			want := map[int][]string{1: {"first"}, 2: {"second"}}[choose]
			assert.Equal(t, want, m.by, "order %v, choose %d", order, choose)
		}
	}
}
