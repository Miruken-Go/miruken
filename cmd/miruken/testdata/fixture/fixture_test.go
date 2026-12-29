package fixture

import (
	"github.com/miruken-go/miruken/v2/handles"
)

type (
	// TestDep is a dependency of a test handler.
	TestDep struct{}

	// TestOrphan has no signal in test files either.
	TestOrphan struct{}
)

// TestHandler depends on a production type and a test type.
type TestHandler struct{}

func (*TestHandler) Hello(
	_ *handles.It, _ Hello, _ *TestDep, _ *Orphan,
) {
}

// Shout is a function handler in a test file that depends on a test type.
func Shout(_ *handles.It, _ Hello, _ *TestDep) {}
