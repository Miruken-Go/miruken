package miruken

import (
	"errors"
	"fmt"
	"reflect"
)

// InvariantPolicy matches equal input values.
type InvariantPolicy struct {
	FilterScope
}

var ErrInvMissingCallback = errors.New("invariant: missing callback argument")

func (p *InvariantPolicy) VariantKey(
	_ any,
) (variant, unknown bool) {
	return false, false
}

func (p *InvariantPolicy) MatchesKey(
	key, otherKey any,
	_ bool,
) (matches, exact bool) {
	if key == otherKey {
		return true, true
	}
	return false, false
}

func (p *InvariantPolicy) Strict() bool {
	return true
}

func (p *InvariantPolicy) Less(
	binding, otherBinding Binding,
) bool {
	if binding == nil {
		panic("binding cannot be nil")
	}
	if otherBinding == nil {
		panic("otherBinding cannot be nil")
	}
	return false
}

func (p *InvariantPolicy) AcceptResults(
	results []any,
) (any, HandleResult, []Effect, []any) {
	return acceptResultsWithEffects(results)
}

func (p *InvariantPolicy) NewMethodBinding(
	method *reflect.Method,
	spec *bindingSpec,
	key any,
) (Binding, error) {
	args, k, err := validateInvariantFunc(method.Type, spec, key, 1)
	if err != nil {
		return nil, &MethodBindingError{method, err}
	}

	return &MethodBinding{
		newFuncCall(method.Func, args),
		spec.bindingBase(), k, *method, spec.lt,
	}, nil
}

func (p *InvariantPolicy) NewFuncBinding(
	fun reflect.Value,
	spec *bindingSpec,
	key any,
) (Binding, error) {
	args, k, err := validateInvariantFunc(fun.Type(), spec, key, 0)
	if err != nil {
		return nil, &FuncBindingError{fun, err}
	}

	return &FuncBinding{
		newFuncCall(fun, args),
		spec.bindingBase(), k, spec.lt,
	}, nil
}

func validateInvariantFunc(
	funType reflect.Type,
	spec *bindingSpec,
	key any,
	skip int,
) (args []arg, ck any, err error) {
	args, ck, index, err := bindSourceArg(funType, spec, key, skip, ErrInvMissingCallback)

	if err2 := buildDependencies(funType, index+skip, funType.NumIn(), args, index); err2 != nil {
		err = errors.Join(err, fmt.Errorf("invariant: %w", err2))
	}

	err = errors.Join(err, checkHandlerReturns("invariant", funType, spec))
	return
}
