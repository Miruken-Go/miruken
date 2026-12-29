package constraint

import (
	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/internal"
)

func First[T miruken.Constraint](
	src miruken.ConstraintSource,
) (first T, ok bool) {
	if internal.IsNil(src) {
		panic("src cannot be nil")
	}
	for _, constraint := range src.Constraints() {
		if c, ok := constraint.(T); ok {
			return c, true
		}
	}
	return
}
