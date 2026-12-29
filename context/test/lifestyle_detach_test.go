package test

import (
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
)

type (
	// Connection counts how often it is disposed.
	Connection struct {
		context.ContextualBase
		disposed  atomic.Int32
		disposing func()
	}

	// Pool is a Connection that owns others.
	Pool struct{ Connection }

	// Pools provides scoped Pools and Channels.
	Pools struct{}

	// Silent is a Contextual that never notifies its observers.
	Silent struct {
		ctx      *context.Context
		disposed atomic.Int32
	}

	// Channel is a Connection provided covariantly.
	Channel struct{ Connection }

	// Channels provides scoped Channels of whatever type is asked for.
	Channels struct{}
)

func (c *Connection) Constructor(
	_ *struct {
		provides.It
		context.Scoped
	},
) {
}

func (c *Connection) SetContext(ctx *context.Context) {
	c.ChangeContext(c, ctx)
}

func (c *Connection) Dispose() {
	c.disposed.Add(1)
	if c.disposing != nil {
		c.disposing()
	}
}

func (p *Pool) SetContext(ctx *context.Context) {
	p.ChangeContext(p, ctx)
}

func (*Pools) Provide(
	_ *struct{ context.Scoped }, it *provides.It,
) any {
	switch it.Key() {
	case reflect.TypeFor[*Pool]():
		return &Pool{}
	case reflect.TypeFor[*Channel]():
		return &Channel{}
	}
	return nil
}

func (s *Silent) Constructor(
	_ *struct {
		provides.It
		context.Scoped
	},
) {
}

func (s *Silent) Context() *context.Context       { return s.ctx }
func (s *Silent) SetContext(ctx *context.Context) { s.ctx = ctx }
func (s *Silent) Dispose()                        { s.disposed.Add(1) }

func (s *Silent) Observe(context.Observer) miruken.Disposable {
	return miruken.DisposableFunc(func() {})
}

func (c *Channel) SetContext(ctx *context.Context) {
	c.ChangeContext(c, ctx)
}

func (*Channels) Provide(
	_ *struct {
		provides.It
		context.Scoped
	},
) any {
	return &Channel{}
}

// A detached instance is disposed once, not again when its context ends.
func TestScopedDetachDisposesOnce(t *testing.T) {
	ctx, err := setup.New().Specs(&Connection{}).Context()
	require.NoError(t, err)

	conn, _, ok, err := miruken.Resolve[*Connection](ctx)
	require.NoError(t, err)
	require.True(t, ok)

	conn.SetContext(nil)
	require.EqualValues(t, 1, conn.disposed.Load())
	ctx.End(nil)
	require.EqualValues(t, 1, conn.disposed.Load())
}

func TestCovariantScopedDetachDisposesOnce(t *testing.T) {
	ctx, err := setup.New().Specs(&Channels{}).Context()
	require.NoError(t, err)

	channel, _, ok, err := miruken.Resolve[*Channel](ctx)
	require.NoError(t, err)
	require.True(t, ok)

	channel.SetContext(nil)
	require.EqualValues(t, 1, channel.disposed.Load())
	ctx.End(nil)
	require.EqualValues(t, 1, channel.disposed.Load())
}

// Detaching in some contexts must not drop instances being cached for others.
func TestScopedDetachKeepsOtherContexts(t *testing.T) {
	const pairs = 8
	root, err := setup.New().Specs(&Connection{}).Context()
	require.NoError(t, err)

	resolve := func(ctx *context.Context) *Connection {
		conn, _, ok, err := miruken.Resolve[*Connection](ctx)
		assert.NoError(t, err)
		assert.True(t, ok)
		return conn
	}

	for range 500 {
		var (
			wg       sync.WaitGroup
			start    = make(chan struct{})
			children [pairs]*context.Context
			leaving  [pairs]*Connection
			arriving [pairs]*Connection
		)
		for i := range pairs {
			leaving[i] = resolve(root.NewChild())
			children[i] = root.NewChild()
		}
		for i := range pairs {
			wg.Go(func() { <-start; leaving[i].SetContext(nil) })
			wg.Go(func() { <-start; arriving[i] = resolve(children[i]) })
		}
		close(start)
		wg.Wait()

		for i := range pairs {
			// Resolving all asks the cache too, not just the context.
			all, _, err := miruken.ResolveAll[*Connection](children[i])
			require.NoError(t, err)
			for _, conn := range all {
				require.Same(t, arriving[i], conn, "one instance per context")
			}
		}
		for _, child := range root.Children() {
			ctx, ok := child.(*context.Context)
			require.True(t, ok)
			ctx.End(nil)
		}
	}
}

// Disposing one instance may detach another that was cached with it.
func TestCovariantScopedDisposeMayDetachSibling(t *testing.T) {
	ctx, err := setup.New().Specs(&Pools{}).Context()
	require.NoError(t, err)

	pool, _, ok, err := miruken.Resolve[*Pool](ctx)
	require.NoError(t, err)
	require.True(t, ok)
	channel, _, ok, err := miruken.Resolve[*Channel](ctx)
	require.NoError(t, err)
	require.True(t, ok)
	pool.disposing = func() { channel.SetContext(nil) }

	ctx.End(nil)
	require.EqualValues(t, 1, pool.disposed.Load())
	require.EqualValues(t, 1, channel.disposed.Load())
}

// Detaching and ending at the same time disposes exactly once.
func TestScopedDetachWhileEndingDisposesOnce(t *testing.T) {
	root, err := setup.New().Specs(&Connection{}).Context()
	require.NoError(t, err)

	for range 20000 {
		child := root.NewChild()
		conn, _, ok, err := miruken.Resolve[*Connection](child)
		require.NoError(t, err)
		require.True(t, ok)

		var wg sync.WaitGroup
		wg.Go(func() { conn.SetContext(nil) })
		wg.Go(func() { child.End(nil) })
		wg.Wait()
		require.EqualValues(t, 1, conn.disposed.Load())
	}
}

// An instance that never reports a detach is still disposed with its context.
func TestScopedSilentContextualIsDisposed(t *testing.T) {
	ctx, err := setup.New().Specs(&Silent{}).Context()
	require.NoError(t, err)

	silent, _, ok, err := miruken.Resolve[*Silent](ctx)
	require.NoError(t, err)
	require.True(t, ok)

	silent.SetContext(nil)
	ctx.End(nil)
	require.EqualValues(t, 1, silent.disposed.Load())
}

// Disposing a detached instance may detach another of the same provider.
func TestScopedDisposeMayDetachAnother(t *testing.T) {
	root, err := setup.New().Specs(&Connection{}).Context()
	require.NoError(t, err)

	first, _, _, err := miruken.Resolve[*Connection](root.NewChild())
	require.NoError(t, err)
	second, _, _, err := miruken.Resolve[*Connection](root.NewChild())
	require.NoError(t, err)
	first.disposing = func() { second.SetContext(nil) }

	done := make(chan struct{})
	go func() { defer close(done); first.SetContext(nil) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("deadlocked")
	}
	require.EqualValues(t, 1, second.disposed.Load())
}
