package test

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
)

type (
	// recorder logs the notifications of a contextual instance.
	recorder struct{ events *[]string }

	// Manual is a Contextual that notifies its observers itself.
	Manual struct {
		ctx      *context.Context
		observer context.ChangingObserver
		disposed int
		// disposedByDetach is the count seen as SetContext returns.
		disposedByDetach int
	}
)

func (r *recorder) ContextChanging(
	_ context.Contextual, _ *context.Context, _ **context.Context,
) {
	*r.events = append(*r.events, "changing")
}

func (r *recorder) ContextChanged(
	context.Contextual, *context.Context, *context.Context,
) {
	*r.events = append(*r.events, "changed")
}

func (m *Manual) Constructor(
	_ *struct {
		provides.It
		context.Scoped
	},
) {
}

func (m *Manual) Context() *context.Context { return m.ctx }
func (m *Manual) Dispose()                  { m.disposed++ }

func (m *Manual) SetContext(ctx *context.Context) {
	old := m.ctx
	if ctx == old {
		return
	}
	if m.observer != nil {
		m.observer.ContextChanging(m, old, &ctx)
		m.disposedByDetach = m.disposed
	}
	m.ctx = ctx
}

func (m *Manual) Observe(observer context.Observer) miruken.Disposable {
	if changing, ok := observer.(context.ChangingObserver); ok {
		m.observer = changing
	}
	return miruken.DisposableFunc(func() { m.observer = nil })
}

func resolveConnection(t *testing.T) (*context.Context, *Connection) {
	t.Helper()
	ctx, err := setup.New().Specs(&Connection{}).Context()
	require.NoError(t, err)
	conn, _, ok, err := miruken.Resolve[*Connection](ctx)
	require.NoError(t, err)
	require.True(t, ok)
	return ctx, conn
}

func requireReturns(t *testing.T, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("deadlocked")
	}
}

// Dispose may use the context of the instance being detached.
func TestScopedDisposeMayUseOwnContext(t *testing.T) {
	_, conn := resolveConnection(t)
	var seen *context.Context
	conn.disposing = func() {
		seen = conn.Context()
		conn.SetContext(nil)
	}

	requireReturns(t, func() { conn.SetContext(nil) })
	require.Nil(t, seen)
	require.EqualValues(t, 1, conn.disposed.Load())
}

// Observers are notified as before, and the instance is disposed afterward.
func TestScopedDetachNotifiesThenDisposes(t *testing.T) {
	_, conn := resolveConnection(t)
	var events []string
	conn.Observe(&recorder{&events})
	conn.disposing = func() { events = append(events, "disposed") }

	conn.SetContext(nil)
	require.Equal(t, []string{"changing", "changed", "disposed"}, events)
}

// A failing observer does not prevent the detached instance being disposed.
func TestScopedDisposedWhenObserverPanics(t *testing.T) {
	_, conn := resolveConnection(t)
	conn.Observe(&panicOnChanged{})

	require.Panics(t, func() { conn.SetContext(nil) })
	require.EqualValues(t, 1, conn.disposed.Load())
}

// A Contextual that does its own notification is disposed while detaching.
func TestScopedManualContextualDisposedOnDetach(t *testing.T) {
	ctx, err := setup.New().Specs(&Manual{}).Context()
	require.NoError(t, err)
	manual, _, ok, err := miruken.Resolve[*Manual](ctx)
	require.NoError(t, err)
	require.True(t, ok)

	manual.SetContext(nil)
	require.Equal(t, 1, manual.disposedByDetach)
	ctx.End(nil)
	require.Equal(t, 1, manual.disposed)
}

type panicOnChanged struct{}

func (*panicOnChanged) ContextChanged(
	context.Contextual, *context.Context, *context.Context,
) {
	panic("observer failed")
}

// Eager is detached by another goroutine while it is still being attached, so
// the detach can coincide with the lifestyle starting to observe it.
type Eager struct {
	context.ContextualBase
	disposed atomic.Int32
	once     sync.Once
	detached sync.WaitGroup
}

func (e *Eager) Constructor(
	_ *struct {
		provides.It
		context.Scoped
	},
) {
	e.Observe(e)
}

func (e *Eager) Dispose()                        { e.disposed.Add(1) }
func (e *Eager) SetContext(ctx *context.Context) { e.ChangeContext(e, ctx) }

// ContextChanged is notified under the lock, which is held briefly so that
// the detach is already waiting when attaching completes.
func (e *Eager) ContextChanged(
	_ context.Contextual, _ *context.Context, newCtx *context.Context,
) {
	if newCtx != nil {
		e.once.Do(func() {
			e.detached.Go(func() { e.SetContext(nil) })
			for start := time.Now(); time.Since(start) < 20*time.Microsecond; {
				runtime.Gosched()
			}
		})
	}
}

// An instance evicted from the cache is disposed by then.
func TestScopedDetachWhileFirstObserved(t *testing.T) {
	root, err := setup.New().Specs(&Eager{}).Context()
	require.NoError(t, err)

	for range 20000 {
		child := root.NewChild()
		first, _, ok, err := miruken.Resolve[*Eager](child)
		require.NoError(t, err)
		require.True(t, ok)
		first.detached.Wait()

		again, _, ok, err := miruken.Resolve[*Eager](child)
		require.NoError(t, err)
		require.True(t, ok)
		if again != first {
			require.EqualValues(t, 1, first.disposed.Load())
		}
		again.detached.Wait()
		child.End(nil)
	}
}

// A panic in Dispose reaches the caller after the detach has completed.
func TestScopedDisposePanicCompletesDetach(t *testing.T) {
	ctx, conn := resolveConnection(t)
	var events []string
	conn.Observe(&recorder{&events})
	conn.disposing = func() { panic("dispose failed") }

	require.PanicsWithValue(t, "dispose failed", func() { conn.SetContext(nil) })
	require.Nil(t, conn.Context())
	require.Equal(t, []string{"changing", "changed"}, events)

	ctx.End(nil)
	require.EqualValues(t, 1, conn.disposed.Load())
}

// Wrapped registers observers with an inner ContextualBase but notifies them
// itself.
type Wrapped struct {
	Manual
	inner context.ContextualBase
}

func (w *Wrapped) Constructor(
	_ *struct {
		provides.It
		context.Scoped
	},
) {
}

func (w *Wrapped) Observe(observer context.Observer) miruken.Disposable {
	w.Manual.Observe(observer)
	return w.inner.Observe(observer)
}

// Such a type is disposed when its context ends rather than on detach, since
// its inner ContextualBase never makes the change that would dispose it.
func TestScopedWrappedContextualDisposedAtEnd(t *testing.T) {
	ctx, err := setup.New().Specs(&Wrapped{}).Context()
	require.NoError(t, err)
	wrapped, _, ok, err := miruken.Resolve[*Wrapped](ctx)
	require.NoError(t, err)
	require.True(t, ok)

	wrapped.SetContext(nil)
	require.Zero(t, wrapped.disposed)
	ctx.End(nil)
	require.Equal(t, 1, wrapped.disposed)
}
