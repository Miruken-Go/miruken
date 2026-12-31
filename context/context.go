package context

import (
	"iter"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/internal/seq"
	slices2 "github.com/miruken-go/miruken/v2/internal/slices"
	"github.com/miruken-go/miruken/v2/provides"
)

type (
	// State represents the state of a Context.
	State uint

	// Reason identifies the cause for the notification.
	Reason uint

	// Contextual represents anything with a Context.
	Contextual interface {
		Context() *Context
		SetContext(*Context)
		Observe(Observer) miruken.Disposable
	}

	// A Context represents the scope at a give point in time.
	// Context has a beginning and an end and can handle callbacks As well As
	// notify observers of lifecycle changes.  In addition, it maintains
	// parent-child relationships and thus can form a graph.
	Context struct {
		miruken.MutableHandlers
		parent    *Context
		state     atomic.Uintptr // written under lock
		children  slices2.Safe[miruken.Traversing]
		observers atomic.Pointer[map[contextObserverType][]*observation]
		lock      sync.Mutex
	}

	// ContextualBase is a base implementation for Contextual.
	ContextualBase struct {
		ctx       *Context
		observers map[contextualObserverType][]*observation
		lock      sync.RWMutex
		scoped    bool // observed by a Scoped lifestyle
	}
)

const (
	StateActive = State(iota)
	StateEnding
	StateEnded
)

const (
	ReasonAlreadyEnded = Reason(iota)
	ReasonUnwinded
	ReasonDisposed
)

// Context

func (c *Context) Parent() miruken.Traversing {
	return c.parent
}

func (c *Context) State() State {
	return State(c.state.Load())
}

func (c *Context) Children() []miruken.Traversing {
	return c.children.Items()
}

func (c *Context) Root() *Context {
	root := c
	for parent, _ := c.Parent().(*Context); parent != nil; parent, _ = parent.Parent().(*Context) {
		root = parent
	}
	return root
}

func (c *Context) HasChildren() bool {
	return len(c.children.Items()) > 0
}

func (c *Context) NewChild() *Context {
	c.ensureActive()
	child := &Context{parent: c}
	child.observers.Store(&map[contextObserverType][]*observation{
		contextEndingObserver: {
			{EndingObserverFunc(func(ctx *Context, reason any) {
				c.notify(contextChildEndingObserver, ctx, reason)
			})}},
		contextEndedObserver: {
			{EndedObserverFunc(func(ctx *Context, reason any) {
				c.removeChild(ctx)
				c.notify(contextChildEndedObserver, ctx, reason)
			})}},
	})
	child.ResetHandlers(miruken.NewProvider(child))
	// Append while still active, so End cannot miss the child.
	c.lock.Lock()
	defer c.lock.Unlock()
	c.ensureActive()
	c.children.Append(child)
	return child
}

func (c *Context) Store(values ...any) *Context {
	providers := slices.Collect(
		seq.Map(slices.Values(values), func(v any) any {
			return miruken.NewProvider(v)
		}))
	c.AppendHandlers(providers...)
	return c
}

func (c *Context) Handle(
	callback any,
	greedy bool,
	composer miruken.Handler,
) miruken.HandleResult {
	if composer == nil {
		composer = &miruken.CompositionScope{Handler: c}
	}
	return c.MutableHandlers.Handle(callback, greedy, composer).
		OtherwiseIf(greedy, func() miruken.HandleResult {
			if parent := c.parent; parent != nil {
				return parent.Handle(callback, greedy, composer)
			}
			return miruken.NotHandled
		})
}

func (c *Context) HandleAxis(
	axis miruken.TraversingAxis,
	callback any,
	greedy bool,
	composer miruken.Handler,
) (result miruken.HandleResult) {
	if composer == nil {
		composer = &miruken.CompositionScope{Handler: c}
	}
	if axis == miruken.TraverseSelf {
		return c.MutableHandlers.Handle(callback, greedy, composer)
	}
	result = miruken.NotHandled
	defer func() {
		if r := recover(); r != nil {
			if ce, ok := r.(miruken.TraversalCircularityError); ok {
				result = result.WithError(ce)
			} else {
				panic(r)
			}
		}
	}()
	for child := range miruken.TraverseAxis(c, axis) {
		if child == c {
			result = result.Or(c.MutableHandlers.Handle(callback, greedy, composer))
		} else if ctx, ok := child.(*Context); ok {
			result = result.Or(ctx.HandleAxis(miruken.TraverseSelf, callback, greedy, composer))
		}
		if result.Stop() || (result.Handled() && !greedy) {
			break
		}
	}
	return result
}

func (c *Context) Observe(observer Observer) miruken.Disposable {
	c.ensureActive()
	if observer == nil {
		return miruken.DisposableFunc(func() {})
	}
	var obsType contextObserverType
	ending, isEnding := observer.(EndingObserver)
	ended, isEnded := observer.(EndedObserver)
	if _, ok := observer.(ChildEndingObserver); ok {
		obsType |= contextChildEndingObserver
	}
	if _, ok := observer.(ChildEndedObserver); ok {
		obsType |= contextChildEndedObserver
	}
	registered := &observation{observer}

	// Another goroutine may end the context, so register against a
	// state which cannot change meanwhile.
	c.lock.Lock()
	state := c.State()
	if isEnding && state == StateActive {
		obsType |= contextEndingObserver
	}
	if isEnded && state != StateEnded {
		obsType |= contextEndedObserver
	}
	c.addObserverLocked(obsType, registered)
	c.lock.Unlock()

	if isEnding && state == StateEnding {
		ending.ContextEnding(c, ReasonAlreadyEnded)
	}
	if isEnded && state == StateEnded {
		ended.ContextEnded(c, ReasonAlreadyEnded)
	}
	return miruken.DisposableFunc(func() {
		c.removeObserver(obsType, registered)
	})
}

func (c *Context) Traverse(
	axis miruken.TraversingAxis,
) iter.Seq[miruken.Traversing] {
	return miruken.TraverseAxis(c, axis)
}

func (c *Context) UnwindToRoot(reason any) *Context {
	return c.Root().Unwind(reason)
}

func (c *Context) Unwind(reason any) *Context {
	if internal.IsNil(reason) {
		reason = ReasonUnwinded
	}
	for _, child := range slices.Backward(c.children.Items()) {
		child.(*Context).End(reason)
	}
	return c
}

func (c *Context) End(reason any) {
	// Only one caller ends the context.
	if !c.transition(StateActive, StateEnding) {
		return
	}
	c.notify(contextEndingObserver, c, reason)
	defer func() {
		c.transition(StateEnding, StateEnded)
		c.notify(contextEndedObserver, c, reason)
	}()
	c.Unwind(nil)
}

func (c *Context) Dispose() {
	c.End(ReasonDisposed)
}

func (c *Context) removeChild(childCtx *Context) {
	c.children.Delete(func(t miruken.Traversing) (bool, bool) {
		match := t == childCtx
		return match, match
	})
}

func (c *Context) transition(from, to State) bool {
	c.lock.Lock()
	defer c.lock.Unlock()
	return c.state.CompareAndSwap(uintptr(from), uintptr(to))
}

// observeEnded registers observer only if the context is still active.
func (c *Context) observeEnded(observer EndedObserver) bool {
	c.lock.Lock()
	defer c.lock.Unlock()
	if c.State() != StateActive {
		return false
	}
	c.addObserverLocked(contextEndedObserver, &observation{observer})
	return true
}

// addObserverLocked registers an observer.  The lock must be held.
func (c *Context) addObserverLocked(
	obsType contextObserverType,
	registered *observation,
) {
	if obsType == contextNoneObserver {
		return
	}
	observers := c.observers.Load()
	var obs map[contextObserverType][]*observation
	if observers != nil {
		obs = make(map[contextObserverType][]*observation, len(*observers))
		for k, v := range *observers {
			os := make([]*observation, len(v))
			copy(os, v)
			obs[k] = os
		}
	} else {
		obs = map[contextObserverType][]*observation{}
	}
	for ot := contextEndingObserver; ot < contextAllObserver; ot <<= 1 {
		if obsType&ot == ot {
			obs[ot] = append(obs[ot], registered)
		}
	}
	c.observers.Store(&obs)
}

func (c *Context) removeObserver(
	obsType contextObserverType,
	registered *observation,
) {
	if obsType == contextNoneObserver {
		return
	}
	c.lock.Lock()
	defer c.lock.Unlock()
	observers := c.observers.Load()
	if observers != nil {
		obs := make(map[contextObserverType][]*observation, len(*observers))
		for k, v := range *observers {
			if i := slices.Index(v, registered); obsType&k == k && i >= 0 {
				obs[k] = slices.Concat(v[:i], v[i+1:])
			} else {
				obs[k] = v
			}
		}
		c.observers.Store(&obs)
	}
}

func (c *Context) notify(
	obsType contextObserverType,
	ctx *Context,
	reason any,
) {
	if observers := c.observers.Load(); observers != nil {
		if obs, ok := (*observers)[obsType]; ok && len(obs) > 0 {
			switch obsType {
			case contextEndingObserver:
				for _, obs := range obs {
					obs.observer.(EndingObserver).ContextEnding(ctx, reason)
				}
			case contextEndedObserver:
				for _, obs := range obs {
					obs.observer.(EndedObserver).ContextEnded(ctx, reason)
				}
			case contextChildEndingObserver:
				for _, obs := range obs {
					obs.observer.(ChildEndingObserver).ChildContextEnding(ctx, reason)
				}
			case contextChildEndedObserver:
				for _, obs := range obs {
					obs.observer.(ChildEndedObserver).ChildContextEnded(ctx, reason)
				}
			default:
			}
		}
	}
}

func (c *Context) ensureActive() {
	if c.State() != StateActive {
		panic("the context has already ended")
	}
}

func New(handlers ...any) *Context {
	context := &Context{}
	context.ResetHandlers(append(handlers, miruken.NewProvider(context))...)
	return context
}

// ContextualBase

func (c *ContextualBase) Context() *Context {
	c.lock.RLock()
	defer c.lock.RUnlock()
	return c.ctx
}

func (c *ContextualBase) ChangeContext(
	contextual Contextual,
	ctx *Context,
) {
	if contextual == nil {
		panic("contextual cannot be nil")
	}
	// Checked under the lock, since a Scoped lifestyle may have just
	// started observing.
	c.lock.Lock()
	if c.scoped {
		c.changeScoped(contextual, ctx)
		return
	}
	defer c.lock.Unlock()
	c.changeLocked(contextual, ctx)
}

// changeScoped makes the change and then, once unlocked, disposes any
// instance it detached.  The lock must be held and is released.
func (c *ContextualBase) changeScoped(
	contextual Contextual,
	ctx *Context,
) {
	// These run in reverse order: collect, unlock, dispose.
	var detached []*instanceObserver
	defer releaseDetached(contextual, &detached)
	defer c.lock.Unlock()
	defer c.takeDetached(&detached)
	c.changeLocked(contextual, ctx)
}

// changeLocked makes the change.  The lock must be held.
func (c *ContextualBase) changeLocked(
	contextual Contextual,
	ctx *Context,
) {
	oldCtx := c.ctx
	if ctx == oldCtx {
		return
	}
	newCtx := ctx
	c.notify(contextual, contextualChangingObserver, oldCtx, &newCtx)
	if oldCtx != nil {
		oldCtx.RemoveHandlers(contextual)
	}
	c.ctx = newCtx
	if newCtx != nil {
		newCtx.InsertHandlers(0, contextual)
	}
	c.notify(contextual, contextualChangedObserver, oldCtx, &newCtx)
}

func (c *ContextualBase) EndContext() {
	if ctx := c.Context(); ctx != nil {
		ctx.End(nil)
	}
}

func (c *ContextualBase) Observe(
	observer Observer,
) miruken.Disposable {
	if observer == nil {
		return miruken.DisposableFunc(func() {})
	}
	var obsType contextualObserverType
	if _, ok := observer.(ChangingObserver); ok {
		obsType |= contextualChangingObserver
	}
	if _, ok := observer.(ChangedObserver); ok {
		obsType |= contextualChangedObserver
	}
	registered := &observation{observer}
	c.addObserver(obsType, registered)
	return miruken.DisposableFunc(func() {
		c.removeObserver(obsType, registered)
	})
}

func (c *ContextualBase) addObserver(
	obsType contextualObserverType,
	registered *observation,
) {
	if obsType == contextualNoneObserver {
		return
	}
	c.lock.Lock()
	defer c.lock.Unlock()
	if o, ok := registered.observer.(*instanceObserver); ok {
		o.deferred = true
		c.scoped = true
	}
	if c.observers == nil {
		c.observers = make(map[contextualObserverType][]*observation)
	}
	for typ := contextualChangingObserver; typ < contextualAllObserver; typ <<= 1 {
		if obsType&typ == typ {
			c.observers[typ] = append(c.observers[typ], registered)
		}
	}
}

// takeDetached collects the observers whose instance awaits disposal.
// The lock must be held.
func (c *ContextualBase) takeDetached(detached *[]*instanceObserver) {
	for _, obs := range c.observers[contextualChangingObserver] {
		if o, ok := obs.observer.(*instanceObserver); ok && o.pending {
			o.pending = false
			*detached = append(*detached, o)
		}
	}
}

func releaseDetached(
	contextual Contextual,
	detached *[]*instanceObserver,
) {
	for _, o := range *detached {
		o.release(contextual)
	}
}

func (c *ContextualBase) removeObserver(
	obsType contextualObserverType,
	registered *observation,
) {
	if obsType == contextualNoneObserver {
		return
	}
	c.lock.Lock()
	defer c.lock.Unlock()
	for typ := contextualChangingObserver; typ < contextualAllObserver; typ <<= 1 {
		if obsType&typ != typ {
			continue
		}
		if observers, ok := c.observers[typ]; ok && len(observers) > 0 {
			for i, obs := range observers {
				if obs == registered {
					copy(observers[i:], observers[i+1:])
					observers[len(observers)-1] = nil
					c.observers[typ] = observers[:len(observers)-1]
					break
				}
			}
		}
	}
}

func (c *ContextualBase) notify(
	contextual Contextual,
	obsType contextualObserverType,
	oldCtx *Context,
	newCtx **Context,
) {
	if observers, ok := c.observers[obsType]; ok && len(observers) > 0 {
		switch obsType {
		case contextualChangingObserver:
			for _, obs := range observers {
				obs.observer.(ChangingObserver).ContextChanging(contextual, oldCtx, newCtx)
			}
		case contextualChangedObserver:
			for _, obs := range observers {
				obs.observer.(ChangedObserver).ContextChanged(contextual, oldCtx, *newCtx)
			}
		default:
		}
	}
}

// Context observers

type (
	// Observer is a generic Context observer.
	Observer = any

	// observation is one registration of an Observer.  Removal compares
	// registrations, since observers such as funcs cannot be compared.
	observation struct{ observer Observer }

	// EndingObserver reports Context is ending.
	EndingObserver interface {
		ContextEnding(ctx *Context, reason any)
	}
	EndingObserverFunc func(ctx *Context, reason any)

	// EndedObserver reports Context ended.
	EndedObserver interface {
		ContextEnded(ctx *Context, reason any)
	}
	EndedObserverFunc func(ctx *Context, reason any)

	// ChildEndingObserver reports child Context is ending.
	ChildEndingObserver interface {
		ChildContextEnding(childCtx *Context, reason any)
	}
	ChildEndingObserverFunc func(ctx *Context, reason any)

	// ChildEndedObserver reports child Context ended.
	ChildEndedObserver interface {
		ChildContextEnded(childCtx *Context, reason any)
	}
	ChildEndedObserverFunc func(ctx *Context, reason any)

	contextObserverType uint
)

const (
	contextEndingObserver = contextObserverType(1 << iota)
	contextEndedObserver
	contextChildEndingObserver
	contextChildEndedObserver
	contextAllObserver  = contextObserverType(1<<iota - 1)
	contextNoneObserver = contextObserverType(0)
)

func (f EndingObserverFunc) ContextEnding(
	ctx *Context,
	reason any,
) {
	f(ctx, reason)
}

func (f EndedObserverFunc) ContextEnded(
	ctx *Context,
	reason any,
) {
	f(ctx, reason)
}

func (f ChildEndingObserverFunc) ChildContextEnding(
	ctx *Context,
	reason any,
) {
	f(ctx, reason)
}

func (f ChildEndedObserverFunc) ChildContextEnded(
	ctx *Context,
	reason any,
) {
	f(ctx, reason)
}

// Contextual observers

type (
	// ChangingObserver reports a Context is contextualChangingObserver.
	ChangingObserver interface {
		ContextChanging(
			contextual Contextual,
			oldCtx *Context,
			newCtx **Context)
	}
	ChangingObserverFunc func(
		contextual Contextual,
		oldCtx *Context,
		newCtx **Context)

	// ChangedObserver reports a Context contextualChangedObserver.
	ChangedObserver interface {
		ContextChanged(
			contextual Contextual,
			oldCtx *Context,
			newCtx *Context)
	}
	ChangedObserverFunc func(
		contextual Contextual,
		oldCtx *Context,
		newCtx *Context)

	contextualObserverType uint
)

const (
	contextualChangingObserver = contextualObserverType(1 << iota)
	contextualChangedObserver
	contextualAllObserver  = contextualObserverType(1<<iota - 1)
	contextualNoneObserver = contextualObserverType(0)
)

func (f ChangingObserverFunc) ContextChanging(
	contextual Contextual,
	oldCtx *Context,
	newCtx **Context,
) {
	f(contextual, oldCtx, newCtx)
}

func (f ChangedObserverFunc) ContextChanged(
	contextual Contextual,
	oldCtx *Context,
	newCtx *Context,
) {
	f(contextual, oldCtx, newCtx)
}

var PublishFromRoot miruken.BuilderFunc = func(handler miruken.Handler) miruken.Handler {
	context, _, ok, err := provides.Type[*Context](handler)
	if !ok || err != nil {
		panic("root context could not be found")
	}

	return miruken.Publish.BuildUp(context.Root())

}
