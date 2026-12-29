package miruken

import (
	"context"
	"fmt"
	"reflect"

	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/promise"
)

type (
	// FuncBinder creates a binding to a function.
	FuncBinder interface {
		NewFuncBinding(
			fun reflect.Value,
			spec *bindingSpec,
			key any,
		) (Binding, error)
	}

	// FuncBindingError reports a failed function binding.
	FuncBindingError struct {
		fun    reflect.Value
		reason error
	}

	// FuncBinding models a `key` Binding to a function.
	FuncBinding struct {
		funcCall
		BindingBase
		key any
		lt  reflect.Type
	}

	// funcCall models a function call with arguments.
	funcCall struct {
		fun      reflect.Value
		funType  reflect.Type   // cached fun.Type()
		argTypes []reflect.Type // cached funType.In(i) for each arg
		args     []arg
	}
)

func newFuncCall(fun reflect.Value, args []arg) funcCall {
	ft := fun.Type()
	n := ft.NumIn()
	argTypes := make([]reflect.Type, n)
	for i := range n {
		argTypes[i] = ft.In(i)
	}
	return funcCall{fun: fun, funType: ft, argTypes: argTypes, args: args}
}

// FuncBindingError

func (e *FuncBindingError) Func() reflect.Value {
	return e.fun
}

func (e *FuncBindingError) Error() string {
	return fmt.Sprintf("invalid function %v: %v", e.fun, e.reason)
}

func (e *FuncBindingError) Unwrap() error {
	return e.reason
}

// FuncBinding

func (b *FuncBinding) Key() any {
	return b.key
}

func (b *FuncBinding) Exported() bool {
	return internal.Exported(b.key) && internal.Exported(b.fun.Interface())
}

func (b *FuncBinding) LogicalOutputType() reflect.Type {
	return b.lt
}

// funcCall

func (f *funcCall) Invoke(
	ctx HandleContext,
	initArgs ...any,
) ([]any, *promise.Promise[[]any], error) {
	ra, pa, err := f.resolveArgs(len(initArgs), ctx)
	if err != nil {
		return nil, nil, err
	} else if pa == nil {
		return callFuncWithArgs(f.fun, ra, initArgs), nil, nil
	}
	return nil, promise.Then(pa, func(ra []reflect.Value) []any {
		return callFuncWithArgs(f.fun, ra, initArgs)
	}), nil
}

func (f *funcCall) resolveArgs(
	fromIndex int,
	ctx HandleContext,
) ([]reflect.Value, *promise.Promise[[]reflect.Value], error) {
	if len(f.args) == 0 {
		return nil, nil, nil
	}
	var promises []*promise.Promise[struct{}]
	resolved := make([]reflect.Value, len(f.args))
	for i, arg := range f.args {
		typ := f.argTypes[fromIndex+i]
		if a, pa, err := arg.resolve(typ, ctx); err != nil {
			return nil, nil, &UnresolvedArgError{arg, err}
		} else if pa == nil { //nolint:gocritic // the first branch declares what the others use
			if arg.flags()&bindingAsync == bindingAsync {
				// Not a promise so lift
				resolved[i] = reflect.ValueOf(promise.Lift(typ, a.Interface()))
			} else {
				resolved[i] = a
			}
		} else if arg.flags()&bindingAsync == bindingAsync {
			// Already a promise so coerce
			resolved[i] = reflect.ValueOf(
				promise.CoerceType(typ, pa.Then(func(v any) any {
					return v.(reflect.Value).Interface()
				})))
		} else {
			idx := i
			promises = append(promises, promise.Then(pa, func(v reflect.Value) struct{} {
				resolved[idx] = v
				return struct{}{}
			}))
		}
	}
	switch len(promises) {
	case 0:
		return resolved, nil, nil
	case 1:
		return nil, promises[0].Return(resolved), nil
	default:
		return nil, promise.All(context.Background(), promises...).Return(resolved), nil
	}
}

// callFuncWithArgs calls the function stored in the fun argument.
// Combines the initial and resolved args as the function input.
// Returns the output results slice.
func callFuncWithArgs(
	fun reflect.Value,
	ra []reflect.Value,
	initArgs []any,
) []any {
	cnt := len(initArgs)
	in := make([]reflect.Value, cnt+len(ra))
	for i, ia := range initArgs {
		in[i] = reflect.ValueOf(ia)
	}
	for i, aa := range ra {
		in[cnt+i] = aa
	}
	results := fun.Call(in)
	if len(results) == 0 {
		return nil
	}
	out := make([]any, len(results))
	for i, v := range results {
		out[i] = v.Interface()
	}
	return out
}

// mergeOutput analyzes the standard function return values and
// normalizes them to produce immediate or asynchronous results.
// If an error is present it is returned immediately.
// If not asynchronous (2nd output is nil) and
//   - last output is an error, return it immediately
//   - first output is a promise, resolve and replace the
//     first output element
//
// Otherwise, if asynchronous (2nd output is promise),
// resolve and repeat steps above.
// Returns the normalized output.
func mergeOutput(
	out []any,
	pout *promise.Promise[[]any],
	err error,
) ([]any, *promise.Promise[[]any], error) {
	if err != nil {
		// if error, fail early
		return out, pout, err
	}
	if pout == nil {
		if len(out) > 0 {
			// if function error (last output), fail early
			if e, ok := out[len(out)-1].(error); ok {
				return nil, nil, e
			} else if pf, ok := out[0].(promise.Reflect); ok && !internal.IsNil(pf) {
				// if first output is a promise. resolve and replace
				return nil, promise.Coerce[[]any](
					pf.Then(func(first any) any {
						oo := make([]any, len(out))
						copy(oo, out)
						oo[0] = first
						return oo
					})), nil
			}
		}
		return out, nil, nil
	}
	// if promise, resolve and check output
	return nil, promise.Then(pout, func(oo []any) []any {
		if len(oo) > 0 {
			// if function error, panic
			if e, ok := oo[len(oo)-1].(error); ok {
				panic(e)
			} else if pf, ok := oo[0].(promise.Reflect); ok && !internal.IsNil(pf) {
				// if first output is a promise. await and replace
				first, err := pf.AwaitAny()
				if err != nil {
					panic(err)
				}

				oo[0] = first
			}
		}
		return oo
	}), nil
}

// mergeOutputAwait is similar to mergeOutput but is expected to be
// called in the context of an asynchronous operation (goroutine)
// from any call to a promise (New, Then, Catch, ...).
// Since this call is already in a goroutine, it will not block the
// initial operation and can use Await to obtain the intermediate
// results.  Should be used in Filter's that perform asynchronous
// operations and want to normalize outputs.
func mergeOutputAwait(
	out []any,
	pout *promise.Promise[[]any],
	err error,
) []any {
	if err != nil {
		// if error, fail early
		panic(err)
	}
	if pout == nil {
		if len(out) > 0 {
			// if function error (last output), panic
			if err, ok := out[len(out)-1].(error); ok {
				panic(err)
			} else if pf, ok := out[0].(promise.Reflect); ok && !internal.IsNil(pf) {
				// if first output is a promise. await and replace
				if first, err := pf.AwaitAny(); err != nil {
					panic(err)
				} else {
					oo := make([]any, len(out))
					copy(oo, out)
					oo[0] = first
					return oo
				}
			}
		}
		return out
	}
	// if promise, await and check output
	if oo, err := pout.Await(); err != nil {
		panic(err)
	} else if len(oo) > 0 {
		// if function error (last output), panic
		if err, ok := oo[len(oo)-1].(error); ok {
			panic(err)
		} else if pf, ok := oo[0].(promise.Reflect); ok && !internal.IsNil(pf) {
			// if first output is a promise. await and replace
			if first, err := pf.AwaitAny(); err != nil {
				panic(err)
			} else {
				oo[0] = first
			}
		}
		return oo
	} else {
		return oo
	}
}
