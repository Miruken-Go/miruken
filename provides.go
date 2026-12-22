package miruken

import (
	"fmt"
	"reflect"

	"github.com/miruken-go/miruken/internal"
	"github.com/miruken-go/miruken/promise"
)

type (
	// Provides results covariantly.
	Provides struct {
		CallbackBase
		key      any
		explicit bool
		parent   *Provides
		handler  any
		binding  Binding
		owner    any
		trigger  Callback
	}

	// ProvidesBuilder builds Provides callbacks.
	ProvidesBuilder struct {
		CallbackBuilder
		key      any
		explicit bool
		parent   *Provides
		owner    any
		trigger  Callback
	}

	// providesPolicy provides values covariantly with lifestyle.
	providesPolicy struct {
		CovariantPolicy
	}

	// Explicit suppresses implied resolution.
	explicit struct{}
)

// Provides

func (p *Provides) Key() any {
	return p.key
}

func (p *Provides) Policy() Policy {
	return providesPolicyIns
}

func (p *Provides) Parent() *Provides {
	return p.parent
}

func (p *Provides) Binding() Binding {
	return p.binding
}

func (p *Provides) Owner() any {
	return p.owner
}

func (p *Provides) Trigger() Callback {
	if trigger := p.trigger; trigger != nil {
		return trigger
	}
	if parent := p.parent; parent != nil {
		return parent.Trigger()
	}
	return nil
}

func (p *Provides) CanDispatch(
	handler any,
	binding Binding,
) (state GuardState, approved bool) {
	if p.inProgress(handler, binding) {
		return GuardState{}, false
	}
	state = GuardState{p.handler, p.binding, true}
	p.handler, p.binding = handler, binding
	return state, true
}

func (p *Provides) RestoreDispatch(state GuardState) {
	if state.Active {
		p.handler, p.binding = state.Handler, state.Binding
	}
}

func (p *Provides) inProgress(
	handler any,
	binding Binding,
) bool {
	if p.handler == handler && p.binding == binding {
		return true
	}
	if parent := p.parent; parent != nil {
		return parent.inProgress(handler, binding)
	}
	return false
}

func (p *Provides) Dispatch(
	handler  any,
	greedy   bool,
	composer Handler,
) (result HandleResult) {
	result = NotHandled
	count := p.ResultCount()
	if !p.explicit && len(p.Constraints()) == 0 {
		if typ, ok := p.key.(reflect.Type); ok {
			if reflect.TypeOf(handler).AssignableTo(typ) {
				result = result.Or(p.ReceiveResult(handler, false, composer))
				if result.stop || (result.handled && !greedy) {
					return result
				}
			}
		}
	}
	return DispatchPolicy(handler, p, greedy, composer).
		OtherwiseHandledIf(p.ResultCount() > count)
}

func (p *Provides) String() string {
	return fmt.Sprintf("provides %+v", p.key)
}

func (p *Provides) Resolve(
	handler Handler,
	many    bool,
) (any, *promise.Promise[any], error) {
	if result := handler.Handle(p, many, nil); result.IsError() {
		return nil, nil, result.Error()
	}
	r, pr := p.Result(many)
	return r, pr, nil
}

// catchPromise swallows promise errors so a failed provider does not fail
// the whole resolution.  It needs no receiver, so it is installed as a plain
// function value instead of an allocating method value.
func catchPromise(pa *promise.Promise[any]) *promise.Promise[any] {
	return promise.Catch(pa, func(error) error {
		return nil
	})
}

// ProvidesBuilder

func (b *ProvidesBuilder) WithKey(
	key any,
) *ProvidesBuilder {
	if internal.IsNil(key) {
		panic("key cannot be nil")
	}
	b.key = key
	return b
}

func (b *ProvidesBuilder) WithParent(
	parent *Provides,
) *ProvidesBuilder {
	b.parent = parent
	return b
}

func (b *ProvidesBuilder) WithOwner(
	owner any,
) *ProvidesBuilder {
	b.owner = owner
	return b
}

func (b *ProvidesBuilder) WithTrigger(
	trigger Callback,
) *ProvidesBuilder {
	b.trigger = trigger
	return b
}

func (b *ProvidesBuilder) WithConstraints(
	constraints ...any,
) *CallbackBuilder {
	var cs []any
	for _, constraint := range constraints {
		if constraint == Explicit {
			b.explicit = true
		} else {
			cs = append(cs, constraint)
		}
	}
	return b.CallbackBuilder.WithConstraints(cs...)
}

func (b *ProvidesBuilder) Build() Provides {
	return Provides{
		CallbackBase: b.CallbackBase(),
		key:          b.key,
		explicit:     b.explicit,
		parent:       b.parent,
		owner: 		  b.owner,
		trigger:      b.trigger,
	}
}

func (b *ProvidesBuilder) New() *Provides {
	p := &Provides{
		CallbackBase: b.CallbackBase(),
		key:          b.key,
		explicit:     b.explicit,
		parent:       b.parent,
		owner:        b.owner,
		trigger:      b.trigger,
	}
	p.SetAcceptPromiseResult(catchPromise)
	return p
}

// Resolve retrieves a value of type parameter T.
// Applies any lifestyle if present.
func Resolve[T any](
	handler     Handler,
	constraints ...any,
) (T, *promise.Promise[T], bool, error) {
	return ResolveKey[T](handler, reflect.TypeFor[T](), constraints...)
}

// ResolveKey retrieves a value of type parameter T with the specified key.
// Applies any lifestyle if present.
func ResolveKey[T any](
	handler     Handler,
	key         any,
	constraints ...any,
) (t T, tp *promise.Promise[T], ok bool, err error) {
	if internal.IsNil(handler) {
		panic("handler cannot be nil")
	}
	var target T
	var builder ProvidesBuilder
	builder.WithConstraints(constraints...)
	builder.WithKey(key).
		IntoTarget(&target)
	p := builder.New()
	if result := handler.Handle(p, false, nil); result.IsError() {
		err = result.Error()
	} else if result.handled {
		ok = true
		if _, pr := p.Result(false); pr != nil {
			tp = promise.Then(pr, func(any) T {
				return target
			})
		} else {
			t = target
		}
	}
	return
}

// ResolveAll retrieves all values of type parameter T.
// Applies any lifestyle if present.
func ResolveAll[T any](
	handler     Handler,
	constraints ...any,
) (t []T, tp *promise.Promise[[]T], err error) {
	if internal.IsNil(handler) {
		panic("handler cannot be nil")
	}
	var target []T
	var builder ProvidesBuilder
	builder.WithConstraints(constraints...)
	builder.WithKey(reflect.TypeFor[T]()).
		IntoTarget(&target)
	p := builder.New()
	if result := handler.Handle(p, true, nil); result.IsError() {
		err = result.Error()
	} else if result.handled {
		if _, pr := p.Result(true); pr != nil {
			tp = pr.IndirectReturn(&target)
		} else {
			t = target
		}
	}
	return
}

// providesPolicy

func (p *providesPolicy) NewCtorBinding(
	typ   reflect.Type,
	ctor  *reflect.Method,
	inits []*reflect.Method,
	spec  *bindingSpec,
	key   any,
) (Binding, error) {
	binding, err := p.CovariantPolicy.NewCtorBinding(typ, ctor, inits, spec, key)
	if err == nil {
		if spec == nil {
			binding.AddFilters(&Single{})
		}
		if err := initLifestyles(binding); err != nil {
			return nil, err
		}
	}
	return binding, err
}

func (p *providesPolicy) NewMethodBinding(
	method *reflect.Method,
	spec   *bindingSpec,
	key    any,
) (Binding, error) {
	binding, err := p.CovariantPolicy.NewMethodBinding(method, spec, key)
	if err == nil {
		if err := initLifestyles(binding); err != nil {
			return nil, err
		}
	}
	return binding, err
}

func (p *providesPolicy) NewFuncBinding(
	fun  reflect.Value,
	spec *bindingSpec,
	key  any,
) (Binding, error) {
	binding, err := p.CovariantPolicy.NewFuncBinding(fun, spec, key)
	if err == nil {
		if err := initLifestyles(binding); err != nil {
			return nil, err
		}
	}
	return binding, err
}

func initLifestyles(binding Binding) error {
	for _, filter := range binding.Filters() {
		if lifestyle, ok := filter.(LifestyleInit); ok {
			if err := lifestyle.InitLifestyle(binding); err != nil {
				return err
			}
		}
	}
	return nil
}

var (
	providesPolicyIns Policy = &providesPolicy{}

	// Explicit suppresses implied resolution.
	Explicit explicit
)
