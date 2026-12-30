package promise

import (
	"context"
	"fmt"
	"sync"
)

// This code was lifted from https://github.com/chebyrash/promise and modified
// to provide runtime support since Go Generics offer limited inspection.

type (
	// Promise represents the eventual completion (or failure) of an asynchronous operation and its resulting value
	Promise[T any] struct {
		base
		value T
	}

	base struct {
		err      error
		ctx      context.Context //nolint:containedctx // scoped to this value
		cancel   context.CancelFunc
		onCancel []func()
		ch       chan struct{}
		once     sync.Once
	}
)

func New[T any](
	ctx context.Context,
	executor func(resolve func(T), reject func(error), onCancel func(func())),
) *Promise[T] {
	if executor == nil {
		panic("missing executor")
	}

	if ctx == nil {
		ctx = context.Background()
	}

	p := &Promise[T]{}
	p.ch = make(chan struct{})
	p.ctx, p.cancel = context.WithCancel(ctx)

	go func() {
		defer p.handlePanic()
		executor(p.resolve, p.reject, func(f func()) {
			p.OnCancel(f)
		})
	}()

	return p
}

func Then[A, B any](p *Promise[A], resolve func(A) B) *Promise[B] {
	executor := func(internalResolve func(B), reject func(error), _ func(func())) {
		result, err := p.Await()
		if err != nil {
			reject(err)
		} else {
			internalResolve(resolve(result))
		}
	}
	if p.ch == nil {
		return newSync(p.ctx, executor)
	}
	return New(p.ctx, executor)
}

func Catch[T any](p *Promise[T], reject func(err error) error) *Promise[T] {
	executor := func(resolve func(T), internalReject func(error), _ func(func())) {
		result, err := p.Await()
		if err != nil {
			internalReject(reject(err))
		} else {
			resolve(result)
		}
	}
	if p.ch == nil {
		return newSync(p.ctx, executor)
	}
	return New(p.ctx, executor)
}

// newSync runs executor on the calling goroutine instead of spawning one.
// Only safe when the caller has already proven executor cannot block —
// i.e. every resolve/reject call inside it is synchronous. The resulting
// promise's ch stays nil (permanently settled), but ctx/cancel are still
// set up via context.WithCancel so an already-canceled parent context is
// still honored by resolve/reject's existing cancellation check. Because
// once is already spent by the time this returns, ch == nil no longer
// implies ctx == nil for promises produced this way — Cancel() on such a
// promise is a safe no-op (once already consumed), not a nil p.cancel panic.
func newSync[T any](
	ctx context.Context,
	executor func(resolve func(T), reject func(error), onCancel func(func())),
) (p *Promise[T]) {
	if ctx == nil {
		ctx = context.Background()
	}
	p = &Promise[T]{}
	p.ctx, p.cancel = context.WithCancel(ctx)
	defer p.handlePanic()
	executor(p.resolve, p.reject, func(f func()) { p.OnCancel(f) })
	return p
}

// OnCancel registers fun to run if the promise is canceled.  It runs at once
// if the promise already was.
func (p *Promise[T]) OnCancel(fun func()) *Promise[T] {
	if fun == nil {
		return p
	}
	onCancelLock.Lock()
	canceled := isCanceled(p.onCancel)
	if !canceled {
		p.onCancel = append(p.onCancel, fun)
	}
	onCancelLock.Unlock()
	if canceled {
		runOnCancel(fun)
	}
	return p
}

func (p *Promise[T]) Cancel() {
	p.once.Do(p.doCancel)
}

func (p *Promise[T]) Await() (T, error) {
	if ch := p.ch; ch != nil {
		if ctx := p.ctx; ctx != nil {
			select {
			case <-ctx.Done():
				p.Cancel()
			case <-ch:
			}
		} else {
			<-ch
		}
	}
	return p.value, p.err
}

func (p *Promise[T]) resolve(value T) {
	p.once.Do(func() {
		// check if the context is canceled
		if ctx := p.ctx; ctx != nil {
			if ctx.Err() != nil {
				p.doCancel()
				return
			}
		}
		p.value = value
		if ch := p.ch; ch != nil {
			close(ch)
		}
	})
}

func (p *Promise[T]) reject(err error) {
	p.once.Do(func() {
		// check if the context is canceled
		if ctx := p.ctx; ctx != nil {
			if ctx.Err() != nil {
				p.doCancel()
				return
			}
		}
		p.err = err
		if ch := p.ch; ch != nil {
			close(ch)
		}
	})
}

func (p *Promise[T]) doCancel() {
	p.cancel()
	p.err = CanceledError{context.Cause(p.ctx)}
	if ch := p.ch; ch != nil {
		close(ch)
	}
	onCancelLock.Lock()
	registered := p.onCancel
	p.onCancel = canceledMarker
	onCancelLock.Unlock()
	for _, fun := range registered {
		runOnCancel(fun)
	}
}

// onCancelLock guards every Promise.onCancel.  One lock serves them all since
// only cancellation takes it, and it keeps a Promise from growing.
var onCancelLock sync.Mutex

// canceledMarker replaces the callbacks of a canceled promise.  OnCancel never
// registers a nil func, so no list of callbacks looks like it.
var canceledMarker = []func(){nil}

func isCanceled(registered []func()) bool {
	return len(registered) == 1 && registered[0] == nil
}

func runOnCancel(fun func()) {
	defer func() {
		_ = recover() // ignore any panics
	}()
	fun()
}

func (p *Promise[T]) handlePanic() {
	err := recover()
	if err == nil {
		return
	}

	switch v := err.(type) {
	case error:
		p.reject(v)
	default:
		p.reject(fmt.Errorf("%+v", v))
	}
}

// Resolve creates a Promise in the resolved state.
func Resolve[T any](value T) *Promise[T] {
	return &Promise[T]{value: value}
}

// Reject creates a Promise in the rejected state.
func Reject[T any](err error) *Promise[T] {
	return &Promise[T]{err: err}
}

// All resolves when all promises have resolved, or rejects immediately upon any of the promises rejecting
func All[T any](
	ctx context.Context,
	promises ...*Promise[T],
) *Promise[[]T] {
	if len(promises) == 0 {
		panic("at lease one promise required")
	}

	return New(ctx, func(resolve func([]T), reject func(error), _ func(func())) {
		resultsChan := make(chan tuple[T, int], len(promises))
		errsChan := make(chan error, len(promises))

		for idx, p := range promises {
			_ = Then(p, func(data T) T {
				resultsChan <- tuple[T, int]{_1: data, _2: idx}
				return data
			})
			_ = Catch(p, func(err error) error {
				errsChan <- err
				return err
			})
		}

		results := make([]T, len(promises))
		for range promises {
			select {
			case result := <-resultsChan:
				results[result._2] = result._1
			case err := <-errsChan:
				reject(err)
				return
			}
		}
		resolve(results)
	})
}

// Race resolves or rejects as soon as any one of the promises resolves or rejects
func Race[T any](
	ctx context.Context,
	promises ...*Promise[T],
) *Promise[T] {
	if len(promises) == 0 {
		panic("missing promises")
	}

	return New(ctx, func(resolve func(T), reject func(error), _ func(func())) {
		valsChan := make(chan T, len(promises))
		errsChan := make(chan error, len(promises))

		for _, p := range promises {
			_ = Then(p, func(data T) T {
				valsChan <- data
				return data
			})
			_ = Catch(p, func(err error) error {
				errsChan <- err
				return err
			})
		}

		select {
		case val := <-valsChan:
			resolve(val)
		case err := <-errsChan:
			reject(err)
		}
	})
}

type tuple[T1, T2 any] struct {
	_1 T1
	_2 T2
}

type CanceledError struct {
	cause error
}

func (e CanceledError) Cause() error {
	return e.cause
}

func (e CanceledError) Error() string {
	if cause := e.cause; cause != nil {
		return "promise: canceled: " + cause.Error()
	}
	return "promise: canceled"
}

func (e CanceledError) Unwrap() error {
	return e.cause
}
