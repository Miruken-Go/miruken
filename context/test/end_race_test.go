package test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

var raced struct{ made, disposed atomic.Int32 }

type Raced struct{ disposed atomic.Bool }

func (r *Raced) Constructor(
	_ *struct {
		provides.It
		context.Scoped
	},
) {
	raced.made.Add(1)
}

func (r *Raced) Dispose() {
	if r.disposed.CompareAndSwap(false, true) {
		raced.disposed.Add(1)
	}
}

func TestEndWhileResolving(t *testing.T) {
	handler, _ := setup.New().Specs(&Raced{}).Context()
	for i := range 500 {
		child := context.New(handler).NewChild()
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				// Fails once the context has ended.
				_, _, _, _ = provides.Type[*Raced](child)
			})
		}
		wg.Go(func() {
			// Staggered so End lands at different points of a resolve.
			time.Sleep(time.Duration(i%50) * time.Microsecond)
			child.End(nil)
		})
		wg.Wait()
	}
	t.Logf("made %d disposed %d", raced.made.Load(), raced.disposed.Load())
	require.Equal(t, raced.made.Load(), raced.disposed.Load(), "made vs disposed")
}

func TestConcurrentEndNotifiesOnce(t *testing.T) {
	for range 500 {
		ctx := context.New()
		var ended atomic.Int32
		ctx.Observe(context.EndedObserverFunc(
			func(*context.Context, any) { ended.Add(1) }))
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() { ctx.End(nil) })
		}
		wg.Wait()
		require.EqualValues(t, 1, ended.Load())
	}
}

func TestNewChildWhileEnding(t *testing.T) {
	for range 2000 {
		parent := context.New()
		var (
			wg    sync.WaitGroup
			child *context.Context
		)
		wg.Go(func() {
			// Panics once the parent has ended.
			defer func() { _ = recover() }()
			child = parent.NewChild()
		})
		wg.Go(func() { parent.End(nil) })
		wg.Wait()
		if child != nil {
			require.Equal(t, context.StateEnded, child.State(), "orphaned child")
		}
	}
}
