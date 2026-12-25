package miruken

import "sync/atomic"

type (
	// Composition wraps a callback for composition.
	Composition struct {
		Trampoline
	}

	// CompositionScope decorates a Handler for composition.
	CompositionScope struct {
		Handler
		// filterOpts memoizes the FilterOptions visible to this scope.
		// A scope wraps an immutable decorator chain and is threaded
		// through every nested dispatch of a call, so the lookup is
		// done once per scope instead of once per dispatch.
		filterOpts atomic.Pointer[FilterOptions]
		// factory memoizes the HandlerRuntimeFactory visible to this
		// scope for the same reason as filterOpts.
		factory atomic.Pointer[mutableHandlerFactory]
	}
)

// Composition

func (c *Composition) Dispatch(
	handler  any,
	greedy   bool,
	composer Handler,
) HandleResult {
	if cb := c.callback; cb != nil {
		return DispatchCallback(handler, cb, greedy, composer)
	}
	var builder HandlesBuilder
	return builder.WithCallback(c).New().
		Dispatch(handler, greedy, composer)
}

// unwrapComposition returns the callback carried by a Composition and true
// when callback is one, otherwise callback itself and false.
//
// A Composition marks a lookup issued by a handler through its composer, as
// opposed to a callback entering from the outside.  Infrastructure handlers
// use it to leave such lookups alone: filters are not applied, axis traversal
// and call semantics are bypassed.  Always test for the marker with this
// function or isComposition instead of asserting the type.
func unwrapComposition(callback any) (inner any, composed bool) {
	if comp, ok := callback.(*Composition); ok {
		return comp.callback, true
	}
	return callback, false
}

// isComposition reports whether callback is a Composition.
func isComposition(callback any) bool {
	_, ok := callback.(*Composition)
	return ok
}

// CompositionScope

func (c *CompositionScope) Handle(
	callback any,
	greedy   bool,
	composer Handler,
) HandleResult {
	if composer == nil {
		composer = c
	}
	if !isComposition(callback) {
		callback = &Composition{Trampoline{callback}}
	}
	return c.Handler.Handle(callback, greedy, composer)
}
