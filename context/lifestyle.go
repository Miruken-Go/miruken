package context

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
)

type (
	// Scoped is a LifestyleProvider that provides instances per Context.
	Scoped struct {
		miruken.LifestyleProvider
		rooted bool
		covar  bool
	}

	// Rooted is a BindingGroup for configuring a rooted scoped lifestyle
	// in which all resolutions are assigned to the root Context.
	Rooted struct {
		miruken.BindingGroup
		Scoped `mode:"rooted"`
	}

	// scopedEntry stores a lazy instance.
	scopedEntry struct {
		mu       sync.Mutex
		done     atomic.Bool // set after instance is written
		instance []any
	}

	// instanceObserver releases one scoped instance, whether it is detached
	// or its context ends, whichever happens first.
	instanceObserver struct {
		detach   func(Contextual, *Context) bool
		released atomic.Bool

		// Set by a ContextualBase, which disposes a detached instance once
		// its lock is released.  Both are guarded by that lock.
		deferred bool
		pending  bool
	}

	// scopedCache maintains a cache of scopedEntry's.
	scopedCache map[any]*scopedEntry

	// scoped is a Filter that caches a known instance per Context.
	scoped struct {
		miruken.Lifestyle
		cache atomic.Pointer[map[*Context]*scopedEntry]
		lock  sync.Mutex
	}

	// scopedCovar is a miruken.Filter that caches covariant instances
	// per Context.  When a Context provides any results, a map of
	// key to instance is maintained using copy-on-write idiom.
	scopedCovar struct {
		miruken.Lifestyle
		cache map[*Context]scopedCache
		lock  sync.RWMutex
	}
)

var (
	ErrScopeInactiveContext = errors.New("scoped: cannot scope instances to an inactive context")
)

// Scoped

func (s *Scoped) InitWithTag(tag reflect.StructTag) error {
	if mode, ok := tag.Lookup("mode"); ok {
		for opt := range strings.SplitSeq(mode, ",") {
			switch opt {
			case "covariant":
				s.covar = true
			case "rooted":
				s.rooted = true
			}
		}
	}
	return nil
}

func (s *Scoped) InitLifestyle(binding miruken.Binding) error {
	if !s.FiltersAssigned() {
		covar := s.covar
		if !covar {
			typ, ok := binding.Key().(reflect.Type)
			covar = ok && internal.IsAny(typ)
		}
		if covar {
			s.SetFilters(&scopedCovar{})
		} else {
			s.SetFilters(&scoped{})
		}
	}
	return nil
}

// scoped

func (s *scoped) Next(
	_ miruken.Filter,
	next miruken.Next,
	ctx miruken.HandleContext,
	provider miruken.FilterProvider,
) (out []any, po *promise.Promise[[]any], err error) {
	key := ctx.Callback.(*provides.It).Key()
	context, abort, err := getContext(key, ctx, provider)
	switch {
	case err != nil:
		return nil, nil, err
	case abort:
		return next.Abort()
	case context == nil:
		return nil, nil, nil
	}

	var entry *scopedEntry
	if cache := s.cache.Load(); cache != nil {
		if e, ok := (*cache)[context]; ok {
			entry = e
		}
	}

	// Use copy-on-write idiom since reads should be more frequent than writes.
	if entry == nil {
		s.lock.Lock()
		if cache := s.cache.Load(); cache != nil {
			if entry = (*cache)[context]; entry == nil {
				cc := maps.Clone(*cache)
				entry = &scopedEntry{}
				cc[context] = entry
				s.cache.Store(&cc)
			}
		} else {
			entry = &scopedEntry{}
			s.cache.Store(&map[*Context]*scopedEntry{context: entry})
		}
		s.lock.Unlock()
	}

	return entry.get(context, s.detach, s.removeContext, next)
}

func (s *scoped) detach(
	_ Contextual,
	ctx *Context,
) bool {
	// Load under the lock so an entry stored concurrently is not lost.
	s.lock.Lock()
	defer s.lock.Unlock()
	if cache := s.cache.Load(); cache != nil {
		if _, ok := (*cache)[ctx]; ok {
			cc := maps.Clone(*cache)
			delete(cc, ctx)
			s.cache.Store(&cc)
			return true
		}
	}
	return false
}

func (s *scoped) removeContext(context *Context) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if cache := s.cache.Load(); cache != nil {
		cc := maps.Clone(*cache)
		delete(cc, context)
		s.cache.Store(&cc)
	}
}

// scopedCovar

func (s *scopedCovar) Next(
	_ miruken.Filter,
	next miruken.Next,
	ctx miruken.HandleContext,
	provider miruken.FilterProvider,
) (out []any, po *promise.Promise[[]any], err error) {
	key := ctx.Callback.(*provides.It).Key()
	context, abort, err := getContext(key, ctx, provider)
	switch {
	case err != nil:
		return nil, nil, err
	case abort:
		return next.Abort()
	case context == nil:
		return nil, nil, nil
	}

	var entry *scopedEntry
	s.lock.RLock()
	if cache := s.cache; cache != nil {
		if keys := cache[context]; keys != nil {
			entry = keys[key]
		}
	}
	s.lock.RUnlock()

	if entry == nil {
		s.lock.Lock()
		if cache := s.cache; cache != nil {
			if keys := cache[context]; keys != nil {
				if entry = keys[key]; entry == nil {
					// If the key is not found, check if any existing instances
					// can satisfy the key before a new instance is provided.
					if typ, ok := key.(reflect.Type); ok {
						for _, v := range keys {
							if v.provides(typ) {
								entry = v
								keys[key] = v
								break
							}
						}
					}
					if entry == nil {
						entry = &scopedEntry{}
						keys[key] = entry
					}
				}
			} else {
				entry = &scopedEntry{}
				cache[context] = scopedCache{key: entry}
			}
		} else {
			entry = &scopedEntry{}
			s.cache = map[*Context]scopedCache{context: {key: entry}}
		}
		s.lock.Unlock()
	}

	return entry.get(context, s.detach, s.removeContext, next)
}

func (s *scopedCovar) detach(
	contextual Contextual,
	ctx *Context,
) bool {
	s.lock.Lock()
	defer s.lock.Unlock()
	// The instance may be cached under more than one key.
	found := false
	maps.DeleteFunc(s.cache[ctx], func(_ any, entry *scopedEntry) bool {
		match := entry.done.Load() && entry.instance[0] == contextual
		found = found || match
		return match
	})
	return found
}

func (s *scopedCovar) removeContext(context *Context) {
	s.lock.Lock()
	defer s.lock.Unlock()
	delete(s.cache, context)
}

// instanceObserver

func (o *instanceObserver) ContextChanging(
	contextual Contextual,
	oldCtx *Context,
	newCtx **Context,
) {
	if oldCtx == *newCtx {
		return
	}
	if *newCtx != nil {
		panic("managed instances cannot change context")
	}
	// Dispose outside the cache lock, so Dispose may detach other instances.
	if o.detach(contextual, oldCtx) {
		if o.deferred {
			o.pending = true
		} else {
			o.release(contextual)
		}
	}
}

func (o *instanceObserver) release(instance any) {
	if o.released.CompareAndSwap(false, true) {
		tryDispose(instance)
	}
}

// scopedEntry

// provides reports whether the constructed instance satisfies typ.  An entry
// still under construction is never read, since its instance is being written.
func (s *scopedEntry) provides(typ reflect.Type) bool {
	if !s.done.Load() {
		return false
	}
	o := s.instance[0]
	return o != nil && reflect.TypeOf(o).AssignableTo(typ)
}

func (s *scopedEntry) get(
	context *Context,
	detach func(Contextual, *Context) bool,
	removeContext func(*Context),
	next miruken.Next,
) (out []any, po *promise.Promise[[]any], err error) {
	// The mutex serializes creation, so concurrent callers wait for the
	// first constructor.  A failed construction is treated as not provided,
	// so another provider may answer, and leaves the entry unset so the
	// next resolution retries.
	if s.done.Load() { // lock-free once created
		return s.instance, nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done.Load() {
		return s.instance, nil, nil
	}
	out, err = createInstance(next, func(out []any) {
		if !internal.Answered(out) {
			return
		}
		var end func()
		if contextual, ok := out[0].(Contextual); ok {
			contextual.SetContext(context)
			observer := &instanceObserver{detach: detach}
			unsubscribe := contextual.Observe(observer)
			end = func() {
				removeContext(context)
				unsubscribe.Dispose()
				observer.release(out[0])
				contextual.SetContext(nil)
			}
		} else {
			end = func() {
				removeContext(context)
				tryDispose(out[0])
			}
		}
		if !context.observeEnded(EndedObserverFunc(
			func(*Context, any) { end() })) {
			// Ended during construction, so nothing else would dispose it.
			end()
			panic(errors.New("scoped: the context ended during construction"))
		}
	})
	if err != nil {
		return nil, nil, nil
	}
	// Only an instance is remembered.  A provider that declines is asked
	// again, since it may answer the next time.
	if internal.Answered(out) {
		s.instance = out
		s.done.Store(true)
	}
	return out, nil, nil
}

// createInstance runs the construction pipeline, awaiting an asynchronous
// result, then lets adopt bind the new instance to its context.  A panic in
// either step is converted to an error and leaves no instance behind.
func createInstance(
	next miruken.Next,
	adopt func(out []any),
) (out []any, err error) {
	defer func() {
		if r := recover(); r != nil {
			out = nil
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("scoped: panic: %v", r)
			}
		}
	}()
	out, po, err := next.Pipe()
	if err == nil && po != nil {
		out, err = po.Await()
	}
	if err == nil && len(out) > 0 {
		adopt(out)
	}
	return out, err
}

func getContext(
	key any,
	ctx miruken.HandleContext,
	provider miruken.FilterProvider,
) (*Context, bool, error) {
	if key == contextType {
		// can't resolve a context contextually
		return nil, false, nil
	}

	rooted := false
	if scp, ok := provider.(*Scoped); ok {
		rooted = scp.rooted
	}

	if !isCompatibleWithParent(ctx, rooted) {
		return nil, false, nil
	}
	context, _, ok, err := provides.Type[*Context](ctx)
	switch {
	case err != nil:
		return nil, false, err
	case !ok || context == nil:
		return nil, true, nil
	case context.State() != StateActive:
		return nil, false, ErrScopeInactiveContext
	case rooted:
		context = context.Root()
	}

	return context, false, nil
}

func isCompatibleWithParent(
	ctx miruken.HandleContext,
	rooted bool,
) bool {
	if parent := ctx.Callback.(*provides.It).Parent(); parent != nil {
		if pb := parent.Binding(); pb != nil {
			for _, filter := range pb.Filters() {
				if scoped, ok := filter.(*Scoped); !ok || (!rooted && scoped.rooted) {
					return false
				}
			}
		}
	}
	return true
}

func tryDispose(instance any) {
	if disposable, ok := instance.(miruken.Disposable); ok {
		disposable.Dispose()
	}
}

var contextType = reflect.TypeFor[*Context]()
