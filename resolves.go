package miruken

import (
	"reflect"
	"unsafe"
)

type (
	// Resolves extends Provides semantics to dispatch a
	// Callback on the resolved handler.
	Resolves struct {
		Provides
		greedy    bool
		succeeded bool
		// The first handler given the callback, when greedy.
		claimed unsafe.Pointer
	}

	// ResolvesBuilder builds Resolves callbacks.
	ResolvesBuilder struct {
		ProvidesBuilder
		greedy bool
	}
)

// Resolves

func (r *Resolves) Succeeded() bool {
	return r.succeeded
}

func (r *Resolves) acceptResult(
	result any,
	composer Handler,
) HandleResult {
	greedy := r.greedy
	if !greedy && r.succeeded {
		return Handled
	}
	if greedy && !r.claim(result) {
		if r.succeeded {
			return Handled
		}
		return NotHandled
	}

	hr := DispatchCallback(result, r.Trigger(), greedy, composer)
	r.succeeded = r.succeeded || hr.handled
	return hr
}

// claim reports whether handler, which is what was resolved, has yet to be
// given the callback.  The same one can be resolved more than once, such as
// when one of its own provider methods could answer for it.
func (r *Resolves) claim(handler any) bool {
	// Only a handler of exactly the requested type is remembered.  Its address
	// identifies it, which it would not across types of no size.
	typ := reflect.TypeOf(handler)
	if typ.Kind() != reflect.Pointer || r.key != typ {
		return true
	}
	ptr := reflect.ValueOf(handler).UnsafePointer()
	r.mu.Lock()
	defer r.mu.Unlock()
	switch r.claimed {
	case nil:
		r.claimed = ptr
	case ptr:
		return false
	}
	return true
}

// ResolvesBuilder

func (b *ResolvesBuilder) WithGreedy(
	greedy bool,
) *ResolvesBuilder {
	b.greedy = greedy
	return b
}

func (b *ResolvesBuilder) Build(callback Callback) *Resolves {
	resolves := &Resolves{
		Provides: b.WithTrigger(callback).BuildValue(),
		greedy:   b.greedy,
	}
	resolves.setAcceptor(resolves)
	return resolves
}
