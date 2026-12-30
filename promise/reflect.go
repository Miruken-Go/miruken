package promise

import (
	"context"
	"reflect"
	"time"
)

type (
	Reflect interface {
		Context() context.Context
		UnderlyingType() reflect.Type
		Then(resolve func(data any) any) *Promise[any]
		Catch(reject func(err error) error) *Promise[any]
		AwaitAny() (any, error)
	}

	internal interface {
		Reflect
		origin() *base
		lift(result any)
		coerce(promise Reflect)
	}
)

// Context returns a context which is done when the promise is canceled.
//
// Asked of a pending promise, it is a child of the promise's context, which
// holds it until that context ends.
func (p *Promise[T]) Context() context.Context {
	parent := p.ctx
	if parent == nil || p.succeeded() {
		return parent
	}
	ctx, cancel := context.WithCancel(parent)
	p.OnCancel(cancel)
	return ctx
}

// succeeded reports whether the promise has settled without being canceled.
func (p *Promise[T]) succeeded() bool {
	if ch := p.ch; ch != nil {
		select {
		case <-ch:
		default:
			return false
		}
	}
	return !p.canceled
}

func (p *Promise[T]) origin() *base {
	return &p.base
}

func (p *Promise[T]) UnderlyingType() reflect.Type {
	return reflect.TypeFor[T]()
}

func (p *Promise[T]) Then(
	res func(data any) any,
) *Promise[any] {
	if res == nil {
		panic("res cannot be nil")
	}
	return derive(&p.base, func(d *base, resolve func(any), reject func(error)) {
		result, err := p.Await()
		d.follow(&p.base)
		if err != nil {
			reject(err)
			return
		}
		resolve(res(result))
	})
}

func (p *Promise[T]) Catch(
	rej func(err error) error,
) *Promise[any] {
	if rej == nil {
		panic("rej cannot be nil")
	}
	return derive(&p.base, func(d *base, resolve func(any), reject func(error)) {
		result, err := p.Await()
		d.follow(&p.base)
		if err != nil {
			reject(rej(err))
			return
		}
		resolve(result)
	})
}

func (p *Promise[T]) AwaitAny() (any, error) {
	return p.Await()
}

func (p *Promise[T]) lift(result any) {
	p.resolve(result.(T))
}

func (p *Promise[T]) coerce(
	promise Reflect,
) {
	if p.ch == nil {
		p.ch = make(chan struct{})
	}
	if p.ctx == nil {
		p.ctx = context.Background()
	}
	promise.Then(func(result any) any {
		var t T
		if result != nil {
			t = result.(T)
		}
		p.resolve(t)
		return nil
	}).Catch(func(err error) error {
		p.reject(err)
		return nil
	})
}

func Inspect(typ reflect.Type) (reflect.Type, bool) {
	if typ != nil && typ.Implements(reflectType) {
		promise := reflect.Zero(typ).Interface().(Reflect)
		return promise.UnderlyingType(), true
	}
	return nil, false
}

func Lift(typ reflect.Type, result any) Reflect {
	if typ.Kind() != reflect.Pointer || !typ.Implements(reflectType) {
		panic("typ must be a promise")
	}
	promise := reflect.New(typ.Elem()).Interface().(internal)
	promise.lift(result)
	return promise
}

func Coerce[T any](
	promise Reflect,
) *Promise[T] {
	await := func(d *base, resolve func(T), reject func(error)) {
		data, err := promise.AwaitAny()
		if source, ok := promise.(internal); ok {
			d.follow(source.origin())
		}
		switch {
		case err != nil:
			reject(err)
		case data != nil:
			resolve(data.(T))
		default:
			var t T
			resolve(t)
		}
	}
	// A new promise, even from a settled one, is awaited asynchronously.
	var ctx context.Context
	if source, ok := promise.(internal); ok {
		ctx = source.origin().ctx
	} else {
		ctx = promise.Context()
	}
	p := &Promise[T]{}
	p.ch = make(chan struct{})
	if p.ctx = ctx; p.ctx == nil {
		p.ctx = context.Background()
	}
	go func() {
		defer p.handlePanic()
		await(&p.base, p.resolve, p.reject)
	}()
	return p
}

func CoerceType(
	typ reflect.Type,
	promise Reflect,
) Reflect {
	if typ.Kind() != reflect.Pointer || !typ.Implements(reflectType) {
		panic("typ must be a promise")
	}
	p := reflect.New(typ.Elem()).Interface().(internal)
	p.coerce(promise)
	return p
}

func Unwrap[T any](
	promise *Promise[*Promise[T]],
) *Promise[T] {
	if promise == nil {
		panic("promise cannot be nil")
	}
	return New(context.Background(), func(resolve func(T), reject func(error), _ func(func())) {
		if pt, err := promise.Await(); err != nil {
			reject(err)
		} else {
			if data, err := pt.Await(); err != nil {
				reject(err)
			} else {
				resolve(data)
			}
		}
	})
}

func Empty() *Promise[struct{}] {
	return Resolve(struct{}{})
}

func RejectEmpty(err error) *Promise[struct{}] {
	return Reject[struct{}](err)
}

func (p *Promise[A]) Return[B any](val B) *Promise[B] {
	return Then(p, func(A) B {
		return val
	})
}

func (p *Promise[A]) IndirectReturn[B any](val *B) *Promise[B] {
	return Then(p, func(A) B {
		return *val
	})
}

// Slice cannot be a method: Go's generic-methods instantiation-cycle
// check (as of go1.27) rejects a zero-type-param method whose return type
// is derived solely from the receiver's own type parameter (*Promise[A] ->
// *Promise[[]A]), even though the instantiation is not actually cyclic.
func Slice[A any](p *Promise[A]) *Promise[[]A] {
	return Then(p, func(a A) []A {
		return []A{a}
	})
}

func (p *Promise[A]) Erase() *Promise[struct{}] {
	return p.Return(struct{}{})
}

func Delay[T any](
	ctx context.Context,
	delay time.Duration,
) *Promise[T] {
	return New(ctx, func(resolve func(T), _ func(error), _ func(func())) {
		time.Sleep(delay)
		var t T
		resolve(t)
	})
}

var reflectType = reflect.TypeFor[Reflect]()
