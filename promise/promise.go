package promise

import (
	"context"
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
		err error
		// ctx is the context the promise was made with, not a child of it.
		// A child would be held by a cancelable parent until the parent ended.
		ctx      context.Context //nolint:containedctx // scoped to this value
		onCancel []func()
		ch       chan struct{}
		once     sync.Once
		canceled bool // set before ch is closed
		doomed   bool // the promise this was made from was canceled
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
	p.ctx = ctx

	go func() {
		defer p.handlePanic()
		executor(p.resolve, p.reject, func(f func()) {
			p.OnCancel(f)
		})
	}()

	return p
}

func Then[A, B any](p *Promise[A], resolve func(A) B) *Promise[B] {
	return derive(&p.base, func(d *base, internalResolve func(B), reject func(error)) {
		result, err := p.Await()
		d.follow(&p.base)
		if err != nil {
			reject(err)
		} else {
			internalResolve(resolve(result))
		}
	})
}

func Catch[T any](p *Promise[T], reject func(err error) error) *Promise[T] {
	return derive(&p.base, func(d *base, resolve func(T), internalReject func(error)) {
		result, err := p.Await()
		d.follow(&p.base)
		if err != nil {
			internalReject(reject(err))
		} else {
			resolve(result)
		}
	})
}

// Recover handles the failure of p.  recovery may supply a value in its place,
// or return an error to reject the result.
func Recover[T any](p *Promise[T], recovery func(err error) (T, error)) *Promise[T] {
	return derive(&p.base, func(d *base, resolve func(T), reject func(error)) {
		result, err := p.Await()
		d.follow(&p.base)
		if err != nil {
			result, err = recovery(err)
		}
		if err != nil {
			reject(err)
		} else {
			resolve(result)
		}
	})
}

// derive makes a promise from source, sharing its context.  Canceling source
// cancels it too, once run has seen that through follow.
//
// When source is permanently settled, run cannot block, so it runs on the
// calling goroutine.  ch stays nil, marking the result settled as well.
func derive[T any](
	source *base,
	run func(derived *base, resolve func(T), reject func(error)),
) *Promise[T] {
	p := &Promise[T]{}
	if p.ctx = source.ctx; p.ctx == nil {
		p.ctx = context.Background()
	}
	execute := func() {
		defer p.handlePanic()
		run(&p.base, p.resolve, p.reject)
	}
	if source.ch == nil {
		execute()
	} else {
		p.ch = make(chan struct{})
		go execute()
	}
	return p
}

// follow records whether source, which must have been awaited, was canceled.
func (b *base) follow(source *base) {
	b.doomed = source.canceled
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
	// Without a channel the promise was settled when it was made.
	if p.ch != nil {
		p.once.Do(p.doCancel)
	}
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
		if p.doomed || p.ctx != nil && p.ctx.Err() != nil {
			p.doCancel()
			return
		}
		p.err = err
		if ch := p.ch; ch != nil {
			close(ch)
		}
	})
}

func (p *Promise[T]) doCancel() {
	var cause error
	if p.ctx != nil {
		cause = context.Cause(p.ctx)
	}
	if cause == nil {
		cause = context.Canceled
	}
	p.err = CanceledError{cause}
	p.canceled = true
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
	if r := recover(); r != nil {
		p.reject(Recovered(r))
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
