package test

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken"
	"github.com/miruken-go/miruken/context"
	"github.com/miruken-go/miruken/provides"
	"github.com/miruken-go/miruken/setup"
)

type (
	// Connection counts how often it is disposed.
	Connection struct {
		context.ContextualBase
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
}

func (c *Channel) SetContext(ctx *context.Context) {
	c.ChangeContext(c, ctx)
}

func (*Channels) Provide(
	_ *struct{ context.Scoped }, _ *provides.It,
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
