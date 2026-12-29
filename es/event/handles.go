package event

import (
	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
)

type (
	// Handles marks a handler for event processing.
	Handles struct {
		miruken.BindingGroup
		handles.It
		Metadata
	}
)
