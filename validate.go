package miruken

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/promise"
)

// bindSourceArg binds the callback or source argument of a handler method,
// deriving the key from a source argument when none was given.  It returns
// the index of the first argument still to be bound.
func bindSourceArg(
	funType reflect.Type,
	spec *bindingSpec,
	key any,
	skip int,
	missing error,
) (args []arg, ck any, index int, err error) {
	args = make([]arg, funType.NumIn()-skip)
	args[0] = spec.arg
	ck = key

	// Source argument must be present if spec
	if len(args) > 1 {
		if source := funType.In(1 + skip); source.AssignableTo(callbackType) {
			args[1] = CallbackArg{}
			if ck == nil {
				ck = internal.AnyType
			}
		} else {
			if ck == nil {
				ck = source
			}
			args[1] = sourceArg{}
		}
		return args, ck, 2, nil
	}

	if _, isSpec := spec.arg.(zeroArg); isSpec {
		err = missing
	} else if ck == nil {
		ck = internal.AnyType
	}
	return args, ck, 1, err
}

// checkHandlerReturns checks the return values of a handler method and
// records the logical output type of the first that is a response.
func checkHandlerReturns(
	variance string,
	funType reflect.Type,
	spec *bindingSpec,
) (err error) {
	numOut := funType.NumOut()
	responded := false

	for i := range numOut {
		out := funType.Out(i)
		switch {
		case out.AssignableTo(internal.ErrorType):
			if i != numOut-1 {
				err = errors.Join(err, fmt.Errorf(
					"%s: error found at index %v must be last return", variance, i))
			}
		case out.AssignableTo(handleResType):
			if i != numOut-1 {
				err = errors.Join(err, fmt.Errorf(
					"%s: HandleResult found at index %v must be last return", variance, i))
			}
		default:
			effect, invalid := ValidEffect(out)
			if effect {
				continue
			}
			if invalid != nil {
				err = errors.Join(err, fmt.Errorf(
					"%s: invalid effect at index %v: %w", variance, i, invalid))
			} else if !responded { // response assumed be first
				responded = true
				if lt, ok := promise.Inspect(out); ok {
					spec.flags |= bindingAsync
					out = lt
				}
				spec.setLogicalOutputType(out)
			}
		}
	}
	return err
}
