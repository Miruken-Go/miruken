package miruken

import (
	"errors"

	"github.com/miruken-go/miruken/v2/internal"
)

type (
	// SemanticFlags enumerates semantic options.
	SemanticFlags uint8

	// CallbackSemantics captures semantic options.
	CallbackSemantics struct {
		Composition
		options   SemanticFlags
		specified SemanticFlags
	}
)

const (
	SemanticNone      SemanticFlags = 0
	SemanticBroadcast SemanticFlags = 1 << iota
	SemanticBestEffort
	SemanticNotify = SemanticBroadcast | SemanticBestEffort
)

var (
	Broadcast  = CallWith(SemanticBroadcast)
	BestEffort = CallWith(SemanticBestEffort)
	Notify     = CallWith(SemanticNotify)
)

func (c *CallbackSemantics) CanInfer() bool {
	return false
}

func (c *CallbackSemantics) CanFilter() bool {
	return false
}

func (c *CallbackSemantics) CanBatch() bool {
	return false
}

func (c *CallbackSemantics) HasOption(options SemanticFlags) bool {
	return (c.options & options) == options
}

func (c *CallbackSemantics) SetOption(options SemanticFlags, enabled bool) {
	if enabled {
		c.options |= options
	} else {
		c.options &= ^options
	}
	c.specified |= options
}

func (c *CallbackSemantics) IsSpecified(options SemanticFlags) bool {
	return (c.specified & options) == options
}

func (c *CallbackSemantics) MergeInto(semantics *CallbackSemantics) {
	c.mergeOption(semantics, SemanticBestEffort)
	c.mergeOption(semantics, SemanticBroadcast)
}

func (c *CallbackSemantics) mergeOption(
	semantics *CallbackSemantics,
	option SemanticFlags,
) {
	if c.IsSpecified(option) && !semantics.IsSpecified(option) {
		semantics.SetOption(option, c.HasOption(option))
	}
}

// callSemantics applies CallbackSemantics.
type callSemantics struct {
	Handler
	semantics CallbackSemantics
}

func (c *callSemantics) Handle(
	callback any,
	greedy bool,
	composer Handler,
) HandleResult {
	if callback == nil {
		return NotHandled
	}
	tryInitializeComposer(&composer, c)
	if inner, composed := unwrapComposition(callback); composed {
		if _, yes := inner.(CallbackSemantics); yes {
			return NotHandled
		}
		return c.Handler.Handle(callback, greedy, composer)
	}
	if cb, ok := callback.(*CallbackSemantics); ok {
		c.semantics.MergeInto(cb)
		if greedy {
			c.Handler.Handle(callback, greedy, composer)
		}
		return Handled
	}
	if c.semantics.IsSpecified(SemanticBroadcast) {
		greedy = c.semantics.HasOption(SemanticBroadcast)
	}
	if c.semantics.IsSpecified(SemanticBestEffort) &&
		c.semantics.HasOption(SemanticBestEffort) {
		if cb, ok := callback.(interface{ allowDeclined() }); ok {
			cb.allowDeclined()
		}
		result := c.Handler.Handle(callback, greedy, composer)
		if result.IsError() && !declined(result.Error()) {
			return result
		}
		return Handled
	}
	return c.Handler.Handle(callback, greedy, composer)
}

// declined reports whether err says that no handler accepted a request.
func declined(err error) bool {
	var notHandledError *NotHandledError
	var rejectedError *RejectedError
	return errors.As(err, &notHandledError) || errors.As(err, &rejectedError)
}

func GetSemantics(handler Handler) *CallbackSemantics {
	if internal.IsNil(handler) {
		panic("handler cannot be nil")
	}
	semantics := &CallbackSemantics{}
	if result := handler.Handle(semantics, true, handler); result.Handled() {
		return semantics
	}
	return nil
}

func CallWith(semantics SemanticFlags) Builder {
	options := CallbackSemantics{
		options:   semantics,
		specified: semantics,
	}
	return BuilderFunc(func(handler Handler) Handler {
		return &callSemantics{handler, options}
	})
}
