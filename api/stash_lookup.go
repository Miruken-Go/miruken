package api

import (
	"reflect"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/provides"
)

// stashHandler is what NewStash returns.  It answers lookups from the map, as
// miruken.With does for its values, so they cost no reflective call and pass
// through no filters.  Everything else goes to the Stash.
//
// It wraps the Stash, rather than Stash having a Handle method, so that a type
// embedding Stash keeps its own methods.
type stashHandler struct {
	stash *Stash
}

func (h stashHandler) Handle(
	callback any,
	greedy bool,
	composer miruken.Handler,
) miruken.HandleResult {
	if lookup, ok := valueLookup(callback); ok {
		if val, _ := h.stash.load(lookup.Key()); val != nil {
			return lookup.ReceiveResult(val, true, composer)
		}
		return miruken.NotHandled
	}
	return miruken.DispatchCallback(h.stash, callback, greedy, composer)
}

// valueLookup returns callback as a lookup which the map alone can answer.
// Lookups for the Stash itself, or with constraints, are left to the Stash.
func valueLookup(callback any) (*provides.It, bool) {
	if composition, ok := callback.(*miruken.Composition); ok {
		callback = composition.Callback()
	}
	var lookup *provides.It
	switch c := callback.(type) {
	case *provides.It:
		lookup = c
	case *miruken.Resolves: // how inference looks up a handler
		lookup = &c.Provides
	default:
		return nil, false
	}
	if typ, ok := lookup.Key().(reflect.Type); ok && stashType.AssignableTo(typ) {
		return nil, false
	}
	return lookup, len(lookup.Constraints()) == 0
}

var stashType = reflect.TypeFor[*Stash]()
