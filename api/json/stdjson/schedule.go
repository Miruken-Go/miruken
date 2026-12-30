package stdjson

import (
	"fmt"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/either"
	"github.com/miruken-go/miruken/v2/maps"
)

type (
	// ScheduledResult is a surrogate for api.ScheduledResult over JSON.
	ScheduledResult []Either[error, any]
)

func (s ScheduledResult) Original(composer miruken.Handler) (any, error) {
	responses := make([]either.Monad[error, any], len(s))
	for i, resp := range s {
		orig, err := resp.Original(composer)
		if err != nil {
			return nil, err
		}

		response, ok := orig.(either.Monad[error, any])
		if !ok {
			return nil, fmt.Errorf("unexpected response %T", orig)
		}
		responses[i] = response
	}
	return &api.ScheduledResult{Responses: responses}, nil
}

// SurrogateMapper

func (m *SurrogateMapper) ReplaceScheduledResult(
	_ *struct {
		maps.It
		maps.Format `to:"application/json"`
	}, result api.ScheduledResult,
	ctx miruken.HandleContext,
) ([]byte, error) {
	sur := make(ScheduledResult, len(result.Responses))
	for i, resp := range result.Responses {
		err := either.Fold(resp, func(e error) error {
			byt, _, _, err := maps.Out[[]byte](ctx, e, api.ToJSON)
			if err == nil {
				sur[i] = Either[error, any]{true, byt}
			}
			return err
		}, func(val any) error {
			byt, _, _, err := maps.Out[[]byte](ctx, val, api.ToJSON)
			if err == nil {
				sur[i] = Either[error, any]{false, byt}
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	byt, _, _, err := maps.Out[[]byte](ctx, sur, api.ToJSON)
	return byt, err
}
