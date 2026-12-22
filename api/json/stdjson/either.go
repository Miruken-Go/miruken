package stdjson

import (
	"encoding/json/jsontext"
	"fmt"
	"reflect"

	"github.com/miruken-go/miruken"
	"github.com/miruken-go/miruken/api"
	"github.com/miruken-go/miruken/either"
	"github.com/miruken-go/miruken/maps"
)

// Either is a surrogate for either.Monad using standard JSON.
type Either[L, R any] struct {
	Left  bool           `json:"left"`
	Value jsontext.Value `json:"value"`
}

func (s Either[L, R]) Original(
	composer miruken.Handler,
) (any, error) {
	if v, _, _, err := maps.Out[any](composer, s.Value, api.FromJson); err != nil {
		return nil, err
	} else {
		if sur, ok := v.(api.Surrogate); ok {
			if v, err = sur.Original(composer); err != nil {
				return nil, err
			}
		}
		if s.Left {
			if l, ok := v.(L); ok {
				return either.Left(l), nil
			}
			return nil, fmt.Errorf("expected left of %s", reflect.TypeFor[L]())
		}
		if r, ok := v.(R); ok {
			return either.Right(r), nil
		}
		return nil, fmt.Errorf("expected right of %s", reflect.TypeFor[R]())
	}
}
