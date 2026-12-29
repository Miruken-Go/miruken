package api

import (
	"errors"
	"fmt"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/promise"
)

type (
	// Message is an envelope for polymorphic payloads.
	Message struct {
		Payload any
	}

	// Surrogate replaces a value with another for api transmission.
	Surrogate interface {
		Original(miruken.Handler) (any, error)
	}

	// Options control api message processing.
	Options struct {
		Polymorphism   miruken.Option[Polymorphism]
		TypeInfoFormat string
		TypeFieldValue string
	}

	// MalformedPayloadError reports an invalid error payload.
	MalformedPayloadError struct {
		Culprit any
	}
)

func (e *MalformedPayloadError) Error() string {
	return fmt.Sprintf("malformed error: %T", e.Culprit)
}

// newStash validates the arguments of Post, Send and Publish and decorates
// the handler with a new Stash to manage transit state.  Invalid arguments
// are programming errors and panic, unlike failures while the message is
// handled, which are returned as errors (see recoverAsError).
func newStash(
	handler miruken.Handler,
	subject any,
	subjectName string,
) miruken.Handler {
	if internal.IsNil(handler) {
		panic("handler cannot be nil")
	}
	if internal.IsNil(subject) {
		panic(subjectName + " cannot be nil")
	}
	return miruken.AddHandlers(handler, NewStash(false))
}

// recoverAsError converts a panic raised while a message is handled into
// an error.  It must be deferred directly so that recover is effective.
//
//nolint:gocritic // err is an out parameter
func recoverAsError(operation string, err *error) {
	if r := recover(); r != nil {
		if e, ok := r.(error); ok {
			*err = e
		} else {
			*err = fmt.Errorf("%s: panic: %v", operation, r)
		}
	}
}

// Post sends a message without an expected response.
// A new Stash is created to manage any transit state.
// Returns an empty promise if the call is asynchronous.
func Post(
	handler miruken.Handler,
	message any,
) (p *promise.Promise[any], err error) {
	stash := newStash(handler, message, "message")
	defer recoverAsError("post", &err)
	return handles.Command(stash, message)
}

// Send sends a request with an expected response.
// A new Stash is created to manage any transit state.
// Returns the TResponse if the call is synchronous or
// a promise of TResponse if the call is asynchronous.
func Send[TResponse any](
	handler miruken.Handler,
	request any,
) (r TResponse, pr *promise.Promise[TResponse], err error) {
	stash := newStash(handler, request, "request")
	defer recoverAsError("send", &err)
	return handles.Request[TResponse](stash, request)
}

// Publish sends a message to all recipients.
// A new Stash is created to manage any transit state.
// Returns an empty promise if the call is asynchronous.
func Publish(
	handler miruken.Handler,
	message any,
) (p *promise.Promise[any], err error) {
	stash := newStash(handler, message, "message")
	defer recoverAsError("publish", &err)
	if pv, err := handles.CommandAll(stash, message); err == nil {
		return pv, nil
	} else {
		if _, ok := errors.AsType[*miruken.NotHandledError](err); ok {
			return nil, nil
		}
		return pv, err
	}
}
