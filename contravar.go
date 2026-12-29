package miruken

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/miruken-go/miruken/v2/internal"
)

// ContravariantPolicy matches related input values.
type ContravariantPolicy struct {
	FilterScope
}

var ErrConMissingCallback = errors.New("contravariant: missing callback argument")

func (p *ContravariantPolicy) VariantKey(
	key any,
) (variant, unknown bool) {
	if typ, ok := key.(reflect.Type); ok {
		return true, internal.IsAny(typ)
	}
	return false, false
}

func (p *ContravariantPolicy) MatchesKey(
	key, otherKey any,
	invariant bool,
) (matches, exact bool) {
	if key == otherKey {
		return true, true
	} else if invariant {
		return false, false
	} else if bt, isType := key.(reflect.Type); isType {
		if internal.IsAny(bt) {
			return true, false
		} else if kt, isType := otherKey.(reflect.Type); isType {
			if kt.AssignableTo(bt) {
				return true, false
			}
			if kt.Kind() == reflect.Pointer && kt.Elem().AssignableTo(bt) {
				return true, false
			}
		}
	}
	return false, false
}

func (p *ContravariantPolicy) Strict() bool {
	return true
}

func (p *ContravariantPolicy) Less(
	binding, otherBinding Binding,
) bool {
	if binding == nil {
		panic("binding cannot be nil")
	}
	if otherBinding == nil {
		panic("otherBinding cannot be nil")
	}
	matches, exact := p.MatchesKey(otherBinding.Key(), binding.Key(), false)
	return !exact && matches
}

func (p *ContravariantPolicy) AcceptResults(
	results []any,
) (any, HandleResult, []Effect, []any) {
	return acceptResultsWithEffects(results)
}

func (p *ContravariantPolicy) NewMethodBinding(
	method *reflect.Method,
	spec *bindingSpec,
	key any,
) (Binding, error) {
	args, k, err := validateContravariantFunc(method.Type, spec, key, 1)
	if err != nil {
		return nil, &MethodBindingError{method, err}
	}

	return &MethodBinding{
		newFuncCall(method.Func, args),
		spec.bindingBase(), k, *method, spec.lt,
	}, nil
}

func (p *ContravariantPolicy) NewFuncBinding(
	fun reflect.Value,
	spec *bindingSpec,
	key any,
) (Binding, error) {
	args, k, err := validateContravariantFunc(fun.Type(), spec, key, 0)
	if err != nil {
		return nil, &FuncBindingError{fun, err}
	}

	return &FuncBinding{
		newFuncCall(fun, args),
		spec.bindingBase(), k, spec.lt,
	}, nil
}

//goland:noinspection DuplicatedCode
func validateContravariantFunc(
	funType reflect.Type,
	spec *bindingSpec,
	key any,
	skip int,
) (args []arg, ck any, err error) {
	args, ck, index, err := bindSourceArg(funType, spec, key, skip, ErrConMissingCallback)

	if err2 := buildDependencies(funType, index+skip, funType.NumIn(), args, index); err2 != nil {
		err = errors.Join(err, fmt.Errorf("contravariant: %w", err2))
	}

	err = errors.Join(err, checkHandlerReturns("contravariant", funType, spec))
	return
}
