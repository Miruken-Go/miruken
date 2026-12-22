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

// CompositionScope

func (c *CompositionScope) Handle(
	callback any,
	greedy   bool,
	composer Handler,
) HandleResult {
	if composer == nil {
		composer = c
	}
	if _, ok := callback.(*Composition); !ok {
		callback = &Composition{Trampoline{callback}}
	}
	return c.Handler.Handle(callback, greedy, composer)
}
