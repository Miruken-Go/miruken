package miruken

import (
	"fmt"
	"maps"
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/promise"
)

type (
	// Lifestyle provides common lifestyle functionality.
	Lifestyle struct{}

	// LifestyleProvider is a FilterProvider of lifestyles.
	LifestyleProvider struct {
		filters []Filter
	}

	// LifestyleInit initializes a Lifestyle from Binding info.
	LifestyleInit interface {
		InitLifestyle(Binding) error
	}
)

// Lifestyle

func (l *Lifestyle) Order() int {
	return FilterStageCreation - 10000
}

// LifestyleProvider

func (l *LifestyleProvider) Required() bool {
	return true
}

func (l *LifestyleProvider) AppliesTo(
	callback Callback,
) bool {
	_, ok := callback.(*Provides)
	return ok
}

func (l *LifestyleProvider) Filters(
	_ Binding,
	_ any,
	_ Handler,
) ([]Filter, error) {
	return l.filters, nil
}

func (l *LifestyleProvider) FiltersAssigned() bool {
	return l.filters != nil
}

func (l *LifestyleProvider) SetFilters(filters ...Filter) {
	l.filters = filters
}

// Single

type (
	// Single LifestyleProvider providing same instance.
	Single struct {
		LifestyleProvider
		covar bool
	}

	// singleEntry stores a lazy instance.
	singleEntry struct {
		mu       sync.Mutex
		done     atomic.Bool // set after instance is written
		instance []any
	}

	// singleCache maintains a cache of singleEntry's.
	singleCache map[any]*singleEntry

	// single is a Filter that caches a known instance.
	single struct {
		Lifestyle
		entry singleEntry
	}

	// singleCovar is a Filter that caches covariant instances.
	// When a Handler provides covariant results, a map of key to
	// instance is maintained using copy-on-write idiom.
	singleCovar struct {
		Lifestyle
		keys atomic.Pointer[singleCache]
		lock sync.Mutex
	}
)

// Single

func (s *Single) InitWithTag(tag reflect.StructTag) error {
	if mode, ok := tag.Lookup("mode"); ok {
		s.covar = mode == "covariant"
	}
	return nil
}

func (s *Single) InitLifestyle(binding Binding) error {
	if !s.FiltersAssigned() {
		covar := s.covar
		if !covar {
			typ, ok := binding.Key().(reflect.Type)
			covar = ok && internal.IsAny(typ)
		}
		if covar {
			s.SetFilters(&singleCovar{})
		} else {
			s.SetFilters(&single{})
		}
	}
	return nil
}

// single

func (s *single) Next(
	_ Filter,
	next Next,
	_ HandleContext,
	_ FilterProvider,
) (out []any, po *promise.Promise[[]any], err error) {
	return s.entry.get(next)
}

// peek returns the instance without running the pipeline.  It is exactly
// the completed branch of Next, which never calls next, so a pipeline that
// starts with this filter can be skipped once the instance exists.
func (s *single) peek() ([]any, bool) {
	if s.entry.done.Load() {
		return s.entry.instance, true
	}
	return nil, false
}

// singleCovar

func (s *singleCovar) Next(
	_ Filter,
	next Next,
	ctx HandleContext,
	_ FilterProvider,
) (out []any, po *promise.Promise[[]any], err error) {
	key := ctx.Callback.(*Provides).Key()

	var entry *singleEntry
	if keys := s.keys.Load(); keys != nil {
		if e, ok := (*keys)[key]; ok {
			entry = e
		}
	}

	// Use copy-on-write idiom since reads should be more frequent than writes.
	if entry == nil {
		s.lock.Lock()
		if keys := s.keys.Load(); keys != nil {
			if entry = (*keys)[key]; entry == nil {
				// If the key is not found, check if any existing instances
				// can satisfy the key before a new instance is provided.
				if typ, ok := key.(reflect.Type); ok {
					for _, v := range *keys {
						if v.provides(typ) {
							entry = v
							break
						}
					}
				}
				if entry == nil {
					entry = &singleEntry{}
				}
				kc := maps.Clone(*keys)
				kc[key] = entry
				s.keys.Store(&kc)
			}
		} else {
			entry = &singleEntry{}
			s.keys.Store(&singleCache{key: entry})
		}
		s.lock.Unlock()
	}

	return entry.get(next)
}

// singleEntry

// provides reports whether the constructed instance satisfies typ.  An entry
// still under construction is never read, since its instance is being written.
func (s *singleEntry) provides(typ reflect.Type) bool {
	if !s.done.Load() {
		return false
	}
	o := s.instance[0]
	return o != nil && reflect.TypeOf(o).AssignableTo(typ)
}

func (s *singleEntry) get(
	next Next,
) (out []any, po *promise.Promise[[]any], err error) {
	// The mutex serializes creation, so concurrent callers wait for the
	// first constructor.  A failed construction is reported to its caller
	// and leaves the entry unset so the next resolution retries.
	if s.done.Load() { // lock-free once created
		return s.instance, nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done.Load() {
		return s.instance, nil, nil
	}
	if out, err = createInstance("single", next); err != nil {
		return nil, nil, err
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
// result and converting a panic into an error.
func createInstance(
	lifestyle string,
	next Next,
) (out []any, err error) {
	defer func() {
		if r := recover(); r != nil {
			out = nil
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("%s: panic: %v", lifestyle, r)
			}
		}
	}()
	out, po, err := next.Pipe()
	if err == nil && po != nil {
		out, err = po.Await()
	}
	return out, err
}
