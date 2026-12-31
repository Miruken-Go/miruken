package api

import (
	"reflect"
	"sync"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
)

type (
	// Stash is a transient storage of data.
	Stash struct {
		root bool
		data map[any]any
		lock sync.RWMutex // handlers and requests may share a stash
	}

	// stashAction defines Stash operations.
	stashAction struct {
		key any
	}

	// stashGet gets a value from the Stash.
	stashGet struct {
		stashAction
		found bool
		val   any
	}

	// stashPut puts a value into the Stash.
	stashPut struct {
		stashAction
		val any
	}

	// stashDrop removes a value from the Stash.
	stashDrop struct {
		stashAction
	}

	// stashAdd stores val only if the key is absent, and reports in val
	// what the key then holds.
	stashAdd struct {
		stashAction
		val any
	}
)

func (s *stashAction) CanFilter() bool {
	return false
}

func (g *stashGet) setValue(val any) {
	g.val = val
	g.found = true
}

// NoConstructor prevents Stash from being created implicitly.
func (s *Stash) NoConstructor() {}

// Provide retrieves an item by key.
func (s *Stash) Provide(
	_ *struct {
		provides.Strict
		provides.NoInfer
	}, p *provides.It,
) any {
	val, _ := s.load(p.Key())
	return val
}

// Get retrieves an item by key.
// Build is considered NotHandled if an item with the key is not found and
// this Stash is not rooted.  This allows retrieval to propagate up the chain.
func (s *Stash) Get(
	_ *handles.It, get *stashGet,
) miruken.HandleResult {
	if val, ok := s.load(get.key); ok {
		get.setValue(val)
	} else if !s.root {
		return miruken.NotHandled
	}
	return miruken.Handled
}

// Put stores an item by key.
func (s *Stash) Put(
	_ *handles.It, put *stashPut,
) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.data[put.key] = put.val
}

// Drop removes an item by key.
func (s *Stash) Add(
	_ *handles.It, add *stashAdd,
) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if val, ok := s.data[add.key]; ok {
		add.val = val
	} else {
		s.data[add.key] = add.val
	}
}

func (s *Stash) Drop(
	_ *handles.It, drop *stashDrop,
) {
	s.lock.Lock()
	defer s.lock.Unlock()
	delete(s.data, drop.key)
}

func StashGetKey(
	handler miruken.Handler,
	key any,
) (val any, ok bool) {
	if internal.IsNil(handler) {
		panic("handler cannot be nil")
	}
	if internal.IsNil(key) {
		panic("key cannot be nil")
	}
	get := &stashGet{}
	get.key = key
	if result := handler.Handle(get, false, nil); result.Handled() {
		val = get.val
		ok = get.found
	}
	return
}

func StashGet[T any](
	handler miruken.Handler,
) (t T, ok bool) {
	if val, ok := StashGetKey(handler, reflect.TypeFor[T]()); ok {
		return val.(T), true
	}
	return
}

func StashPutKey(
	handler miruken.Handler,
	key any,
	val any,
) error {
	if internal.IsNil(handler) {
		panic("handler cannot be nil")
	}
	if internal.IsNil(key) {
		panic("key cannot be nil")
	}
	put := &stashPut{val: val}
	put.key = key
	if result := handler.Handle(put, false, nil); result.IsError() {
		return result.Error()
	} else if !result.Handled() {
		return &miruken.NotHandledError{Callback: put}
	}
	return nil
}

func StashPut[T any](
	handler miruken.Handler,
	val T,
) error {
	return StashPutKey(handler, reflect.TypeFor[T](), val)
}

// stashAddKey stores val unless another caller stored the key first, and
// returns the value kept.
func stashAddKey(
	handler miruken.Handler,
	key any,
	val any,
) (any, error) {
	add := &stashAdd{val: val}
	add.key = key
	if result := handler.Handle(add, false, nil); result.IsError() {
		return val, result.Error()
	} else if !result.Handled() {
		return val, &miruken.NotHandledError{Callback: add}
	}
	return add.val, nil
}

func stashAddTyped[T any](handler miruken.Handler, val T) (T, error) {
	kept, err := stashAddKey(handler, reflect.TypeFor[T](), val)
	t, _ := kept.(T) // a nil interface value has no dynamic type
	return t, err
}

// StashGetOrPutKey returns the value of key, storing val if there is none.
// Callers who miss at the same time all receive the value that was kept.
func StashGetOrPutKey(
	handler miruken.Handler,
	key any,
	val any,
) (any, error) {
	v, ok := StashGetKey(handler, key)
	if !ok {
		return stashAddKey(handler, key, val)
	}

	return v, nil
}

func StashGetOrPut[T any](
	handler miruken.Handler,
	val T,
) (T, error) {
	v, ok := StashGet[T](handler)
	if !ok {
		return stashAddTyped(handler, val)
	}

	return v, nil
}

func StashGetOrPutKeyFunc(
	handler miruken.Handler,
	key any,
	fun func() (any, *promise.Promise[any]),
) (any, *promise.Promise[any], error) {
	if fun == nil {
		panic("fun cannot be nil")
	}
	v, ok := StashGetKey(handler, key)
	if !ok {
		val, pv := fun()
		if pv != nil {
			return nil, promise.Then(pv, func(res any) any {
				kept, err := stashAddKey(handler, key, res)
				if err != nil {
					panic(err)
				}
				return kept
			}), nil
		}

		kept, err := stashAddKey(handler, key, val)
		return kept, nil, err
	}

	return v, nil, nil
}

func StashGetOrPutFunc[T any](
	handler miruken.Handler,
	fun func() (T, *promise.Promise[T]),
) (T, *promise.Promise[T], error) {
	if fun == nil {
		panic("fun cannot be nil")
	}
	v, ok := StashGet[T](handler)
	if !ok {
		val, pv := fun()
		if pv != nil {
			return val, promise.Then(pv, func(res T) T {
				kept, err := stashAddTyped(handler, res)
				if err != nil {
					panic(err)
				}
				return kept
			}), nil
		}

		kept, err := stashAddTyped(handler, val)
		return kept, nil, err
	}

	return v, nil, nil
}

func StashDropKey(
	handler miruken.Handler,
	key any,
) (err error) {
	if internal.IsNil(handler) {
		panic("handler cannot be nil")
	}
	if internal.IsNil(key) {
		panic("key cannot be nil")
	}
	drop := &stashDrop{}
	drop.key = key
	if result := handler.Handle(drop, false, nil); result.IsError() {
		err = result.Error()
	} else if !result.Handled() {
		err = &miruken.NotHandledError{Callback: drop}
	}
	return
}

func StashDrop[T any](
	handler miruken.Handler,
) error {
	return StashDropKey(handler, reflect.TypeFor[T]())
}

// load reads the value stored under key.
func (s *Stash) load(key any) (val any, ok bool) {
	s.lock.RLock()
	defer s.lock.RUnlock()
	val, ok = s.data[key]
	return
}

// NewStash returns a handler holding a new Stash of transient data.
// When root is true, retrieval will not fail if not found.
func NewStash(root bool) miruken.Handler {
	return stashHandler{&Stash{
		root: root,
		data: make(map[any]any),
	}}
}
