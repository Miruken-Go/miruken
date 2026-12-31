package miruken

import (
	stdcontext "context"
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/promise"
)

type (
	batching interface {
		CompleteBatch(Handler) (any, *promise.Promise[any], error)
	}

	batch struct {
		MutableHandlers
		tags map[any]struct{}
		lock sync.Mutex // one batcher of each type
	}

	noBatch struct {
		Trampoline
	}

	batchHandler struct {
		Handler
		batch atomic.Pointer[batch] // nil once completed
	}

	noBatchHandler struct {
		Handler
	}

	// Batched wraps a Callback participating in a batch operation.
	Batched[T any] struct {
		Source   T
		Callback Callback
	}
)

// batch

func (b *batch) ShouldBatch(tag any) bool {
	if len(b.tags) == 0 {
		return true
	}
	_, ok := b.tags[tag]
	return ok
}

// batcher returns the batcher of type typ, adding one if the batch has none.
// An interface cannot be constructed, so it only finds an existing batcher.
func (b *batch) batcher(typ reflect.Type) (any, bool) {
	b.lock.Lock()
	defer b.lock.Unlock()
	for _, handler := range b.Handlers() {
		if reflect.TypeOf(handler).AssignableTo(typ) {
			return handler, true
		}
	}
	if typ.Kind() == reflect.Interface {
		return nil, false
	}
	batcher, err := internal.NewWithTag(typ, "")
	if err != nil {
		return nil, false
	}
	b.AppendHandlers(batcher)
	return batcher, true
}

func (b *batch) Complete(
	composer Handler,
) *promise.Promise[[]any] {
	var results []*promise.Promise[any]
	for _, handler := range b.Handlers() {
		if c, ok := handler.(batching); ok {
			if r, pr, err := c.CompleteBatch(composer); err != nil {
				return promise.Reject[[]any](err)
			} else if pr == nil {
				results = append(results, promise.Resolve(r))
			} else {
				results = append(results, pr)
			}
		}
	}
	if len(results) == 0 {
		return promise.Resolve([]any{})
	}
	return promise.All(stdcontext.Background(), results...)
}

func (b *noBatch) CanBatch() bool {
	return false
}

// batchHandler

func (b *batchHandler) NoConstructor() {}

func (b *batchHandler) Handle(
	callback any,
	greedy bool,
	composer Handler,
) HandleResult {
	if callback == nil {
		return NotHandled
	}
	tryInitializeComposer(&composer, b)
	cb, _ := unwrapComposition(callback)
	switch cb := cb.(type) {
	case *Provides:
		if typ, ok := cb.key.(reflect.Type); ok {
			if typ == batchType {
				if batch := b.batch.Load(); batch != nil {
					return cb.ReceiveResult(batch, true, composer)
				}
			} else if typ.Implements(batchingType) {
				if batch := b.batch.Load(); batch != nil {
					if batcher, ok := batch.batcher(typ); ok {
						return cb.ReceiveResult(batcher, true, composer)
					}
				}
			}
		}
	default:
		if batch := b.batch.Load(); batch != nil {
			if check, ok := callback.(interface {
				CanBatch() bool
			}); !ok || check.CanBatch() {
				if r := batch.Handle(callback, greedy, composer); r.Handled() && !r.Stop() {
					return r
				}
			}
		}
	}
	return b.Handler.Handle(callback, greedy, composer)
}

func (b *batchHandler) Complete(
	promises ...*promise.Promise[any],
) *promise.Promise[[]any] {
	batch := b.batch.Swap(nil)
	if batch == nil {
		panic("batch has already completed")
	}
	results := batch.Complete(b)
	if len(promises) == 0 {
		return results
	}

	return promise.Then(results, func(res []any) []any {
		if _, err := promise.All(stdcontext.Background(), promises...).
			Await(); err != nil {
			panic(err)
		}
		return res
	})
}

func (b *noBatchHandler) Handle(
	callback any,
	greedy bool,
	composer Handler,
) HandleResult {
	if callback == nil {
		return NotHandled
	}
	tryInitializeComposer(&composer, b)
	cb, _ := unwrapComposition(callback)
	if p, ok := cb.(*Provides); ok && p.Key() == batchType {
		return NotHandled
	}
	nb := &noBatch{}
	nb.callback = callback
	return b.Handler.Handle(nb, greedy, composer)
}

func Batch(
	handler Handler,
	configure func(Handler),
	tags ...any,
) *promise.Promise[[]any] {
	if internal.IsNil(handler) {
		panic("handler cannot be nil")
	}
	if configure == nil {
		panic("configure cannot be nil")
	}
	batch := newBatchHandler(handler, tags...)
	configure(batch)
	return batch.Complete()
}

func BatchAsync[T any](
	handler Handler,
	configure func(Handler) *promise.Promise[T],
	tags ...any,
) *promise.Promise[[]any] {
	if internal.IsNil(handler) {
		panic("handler cannot be nil")
	}
	if configure == nil {
		panic("configure cannot be nil")
	}
	batch := newBatchHandler(handler, tags...)
	return batch.Complete(promise.Coerce[any](configure(batch)))
}

func BatchTag[T any](
	handler Handler,
	configure func(Handler),
) *promise.Promise[[]any] {
	return Batch(handler, configure, reflect.TypeFor[T]())
}

func BatchTagAsync[T any, E any](
	handler Handler,
	configure func(Handler) *promise.Promise[T],
) *promise.Promise[[]any] {
	return BatchAsync(handler, configure, reflect.TypeFor[E]())
}

var NoBatch BuilderFunc = func(handler Handler) Handler {
	if internal.IsNil(handler) {
		panic("handler cannot be nil")
	}
	return &noBatchHandler{handler}
}

// GetBatch returns the batcher of type TB in the current batch, adding one if
// needed.  It returns the zero value when there is no batch, or the batch was
// not started for every one of the tags.
func GetBatch[TB batching](handler Handler, tags ...any) TB {
	var tb TB
	if batch, _, ok, err := Resolve[*batch](handler); ok && err == nil && batch != nil {
		for _, tag := range tags {
			if !batch.ShouldBatch(tag) {
				return tb
			}
		}
		if batcher, ok := batch.batcher(reflect.TypeFor[TB]()); ok {
			return batcher.(TB)
		}
	}
	return tb
}

func newBatchHandler(handler Handler, tags ...any) *batchHandler {
	b := &batchHandler{Handler: handler}
	b.batch.Store(newBatch(tags...))
	return b
}

func newBatch(tags ...any) *batch {
	if len(tags) == 0 {
		return &batch{}
	}
	tagMap := make(map[any]struct{})
	for _, tag := range tags {
		tagMap[tag] = struct{}{}
	}
	return &batch{tags: tagMap}
}

var (
	batchType    = reflect.TypeFor[*batch]()
	batchingType = reflect.TypeFor[batching]()
)
