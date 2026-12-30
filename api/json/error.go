package json

import (
	"errors"
	"log/slog"

	"github.com/go-logr/logr"
	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/args"
	"github.com/miruken-go/miruken/v2/maps"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/validates"
)

// Outcome is a surrogate for validates.Outcome over JSON.
type Outcome []struct {
	PropertyName string
	Errors       []string
	Nested       Outcome
}

func (s Outcome) Original(miruken.Handler) (any, error) {
	return surrogateToOutcome(s), nil
}

func (m *SurrogateMapper) ReplaceOutcome(
	_ *struct {
		maps.It
		maps.Format `to:"application/json"`
	}, outcome *validates.Outcome,
	ctx miruken.HandleContext,
) ([]byte, error) {
	sur := outcomeToSurrogate(outcome)
	js, _, _, err := maps.Out[[]byte](ctx, sur, api.ToJSON)
	return js, err
}

func outcomeToSurrogate(outcome *validates.Outcome) Outcome {
	var sur Outcome //nolint:prealloc // no fields must stay null, not []
	for _, field := range outcome.Fields() {
		var messages []string
		var children Outcome
		for _, err := range outcome.FieldErrors(field) {
			if child, ok := err.(*validates.Outcome); ok { //nolint:errorlint // a wrapped Outcome stays an ordinary error to keep its message
				children = append(children, outcomeToSurrogate(child)...)
			} else {
				messages = append(messages, err.Error())
			}
		}
		sur = append(sur, struct {
			PropertyName string
			Errors       []string
			Nested       Outcome
		}{
			PropertyName: field,
			Errors:       messages,
			Nested:       children,
		})
	}
	return sur
}

func surrogateToOutcome(surrogate Outcome) *validates.Outcome {
	outcome := &validates.Outcome{}
	for _, sur := range surrogate {
		field := sur.PropertyName
		if failures := sur.Errors; len(failures) > 0 {
			for _, msg := range failures {
				outcome.AddError(field, errors.New(msg))
			}
		}
		if nested := sur.Nested; len(nested) > 0 {
			outcome.AddError(field, surrogateToOutcome(nested))
		}
	}
	return outcome
}

// Error is a surrogate for a generic error over JSON.
type Error struct {
	Message string
}

func (s *Error) Original(miruken.Handler) (any, error) {
	return errors.New(s.Message), nil
}

func (m *SurrogateMapper) ReplaceError(
	_ *struct {
		maps.It
		maps.Format `to:"application/json"`
	}, err error,
	_ *struct{ args.Optional }, logger logr.Logger,
	ctx miruken.HandleContext,
) ([]byte, error) {
	message := err.Error()
	// What panicked is logged here, and not sent to whoever called.
	if _, ok := errors.AsType[promise.PanicError](err); ok {
		logPanic(logger, err)
		message = "internal server error"
	}
	sur := Error{message}
	js, _, _, err := maps.Out[[]byte](ctx, sur, api.ToJSON)
	return js, err
}

// logPanic logs err with logger, or the default one when none is configured.
func logPanic(logger logr.Logger, err error) {
	if logger.GetSink() == nil {
		slog.Error("recovered from a panic", "error", err)
	} else {
		logger.Error(err, "recovered from a panic")
	}
}
