package miruken

import (
	"container/list"
	"reflect"
	"slices"

	"github.com/miruken-go/miruken/promise"
)

type (
	// inferenceHandler aggregates the bindings of a set of
	// handlers to provide a central point of interception
	// for inference capability.
	inferenceHandler struct {
		runtime *HandlerRuntime
	}

	// inferenceGuard prevents the same handler from being
	// called too many times during a dispatch.  This can
	// occur when a handler matches multiple bindings for
	// the same callback (covariance and contravariance).
	//
	// e.g.
	// type ListProvider struct{}
	//
	// func (f *ListProvider) ProvideFooSlice(*provides.Build) []*Foo {
	//	  return []*Foo{{Counted{1}}, {Counted{2}}}
	// }
	//
	//  func (f *ListProvider) ProvideFooArray(*provides.Build) [2]*Bar {
	//	  return [2]*Bar{{Counted{3}}, {Counted{4}}}
	// }
	//
	// would result in ListProvider being called too many times and
	// resulting in additional resolved Counted instances.
	//
	// type (
	//    Counted struct { count int }
	//    Foo     struct { Counted }
	//    Bar     struct { Counted }
	// )
	//
	// var counted []Counter
	// miruken.ResolveAll(handler, &counted)
	//
	inferenceGuard struct {
		first reflect.Type
		more  map[reflect.Type]struct{}
	}
)

func (h *inferenceHandler) Handle(
	callback any,
	greedy   bool,
	composer Handler,
) HandleResult {
	return DispatchCallback(h, callback, greedy, composer)
}

func (h *inferenceHandler) DispatchPolicy(
	policy   Policy,
	callback Callback,
	greedy   bool,
	composer Handler,
) HandleResult {
	if test, ok := callback.(interface{ CanInfer() bool }); ok && !test.CanInfer() {
		return NotHandled
	}
	return h.runtime.Dispatch(policy, h, callback, greedy, composer, &inferenceGuard{})
}

func (h *inferenceHandler) SuppressDispatch() {}

// methodIntercept intercepts method Binding invocations.
type methodIntercept struct {
	*MethodBinding
	typ reflect.Type
}

func (b *methodIntercept) Filters() []FilterProvider {
	return nil
}

func (b *methodIntercept) SkipFilters() bool {
	return true
}

func (b *methodIntercept) Invoke(
	ctx      HandleContext,
	initArgs ...any,
) ([]any, *promise.Promise[[]any], error) {
	typ := b.typ
	callback := ctx.Callback
	parent, _ := callback.(*Provides)
	var builder ResolvesBuilder
	builder.WithConstraints(Explicit)
	builder.
		WithGreedy(ctx.Greedy).
		WithParent(parent).
		WithKey(typ)
	resolves := builder.New(callback)
	if result := ctx.Handle(resolves, true, nil); result.IsError() {
		return nil, nil, result.Error()
	} else if _, p := resolves.Result(false); p != nil {
		return nil, promise.Then(p, func(res any) []any {
			if !resolves.Succeeded() {
				panic(&NotHandledError{callback})
			}
			// Since this promise will be added to the actual callback's
			// results, return nil to ensure it is filtered out during a
			// call to Callback.Result().
			return nil
		}), nil
	} else {
		// Make the HandleResult the effective return to no
		// additional results are added to the actual callback.
		return []any{result}, nil, nil
	}
}

// CanDispatch is needed to prevent more than one method binding
// for the same handler from being inferred since only one is
// needed to initiate a ResolveAll for that handler type to
// dispatch the callback to all matching handlers.  Otherwise,
// multiple ResolveAll's will occur and the callback will be
// dispatched too many times to the same handlers.
func (g *inferenceGuard) CanDispatch(
	handler any,
	binding Binding,
) (state GuardState, approved bool) {
	if methodBinding, ok := binding.(*methodIntercept); ok {
		typ := methodBinding.typ
		switch {
		case g.first == nil:
			g.first = typ
		case g.first == typ:
			return GuardState{}, false
		case g.more == nil:
			g.more = map[reflect.Type]struct{}{typ: {}}
		default:
			if _, found := g.more[typ]; found {
				return GuardState{}, false
			}
			g.more[typ] = struct{}{}
		}
	}
	return GuardState{}, true
}

func (g *inferenceGuard) RestoreDispatch(GuardState) {}

func NewInferenceHandler(
	factory HandlerRuntimeFactory,
	specs   []HandlerSpec,
) Handler {
	if factory == nil {
		panic("factory cannot be nil")
	}
	bindings := make(policyBindingMap)
	for _, spec := range specs {
		if runtime, added, err := factory.Register(spec); err != nil {
			panic(err)
		} else if added {
			var ht reflect.Type
			if h, ok := runtime.spec.(TypeSpec); ok {
				ht = h.Type()
			}
			for policy, bs := range runtime.bindings {
				pb := bindings.forPolicy(policy)
				// Us bs.index vs bs.variant since inference ONLY needs a
				// single binding to infer the handler type for a
				// specific key.
				for key, elem := range bs.index {
					if binding := firstInferable(elem, key); binding != nil {
						linkBinding(policy, binding, pb, ht)
					}
				}
				// Only need the first of each invariant since it is
				// just to link the actual handler runtime.
				for _, bs := range bs.invariant {
					if i := slices.IndexFunc(bs, inferable); i >= 0 {
						linkBinding(policy, bs[i], pb, ht)
					}
				}
			}
		}
	}
	return &inferenceHandler{
		&HandlerRuntime{
			spec:     TypeSpec{inferHandlerType},
			bindings: bindings,
		},
	}
}

// firstInferable returns the first Binding for key, starting at
// elem, that can create an inference link, or nil if none can.
func firstInferable(elem *list.Element, key any) Binding {
	for ; elem != nil; elem = elem.Next() {
		if b, ok := elem.Value.(Binding); ok && b.Key() == key && inferable(b) {
			return b
		}
	}
	return nil
}

// inferable reports whether binding was not marked NoInfer.
func inferable(binding Binding) bool {
	b, ok := binding.(interface{ NoInfer() bool })
	return !ok || !b.NoInfer()
}

func linkBinding(
	policy   Policy,
	binding  Binding,
	bindings *indexedBindingList,
	typ      reflect.Type,
) {
	switch b := binding.(type) {
	case *CtorBinding:
		bindings.insert(policy, b)
	case *MethodBinding:
		bindings.insert(policy, &methodIntercept{b, typ})
	case *FuncBinding:
		bindings.insert(policy, b)
	}
}

var inferHandlerType = reflect.TypeFor[*inferenceHandler]()
