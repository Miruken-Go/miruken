package test

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/miruken-go/miruken/v2/promise"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests pin how cancellation reaches a promise and those made from it.

// pending returns a promise which settles only if release is closed.
func pending(
	ctx context.Context,
	release <-chan struct{},
) *promise.Promise[int] {
	return promise.New(ctx, func(resolve func(int), _ func(error), _ func(func())) {
		<-release
		resolve(1)
	})
}

func canceled(t *testing.T, p promise.Reflect) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := p.AwaitAny()
		done <- err
	}()
	select {
	case err := <-done:
		var ce promise.CanceledError
		require.ErrorAs(t, err, &ce)
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(2 * time.Second):
		t.Fatal("not canceled")
	}
}

func TestCancelReachesDerivedPromises(t *testing.T) {
	release := make(chan struct{})
	defer close(release)

	derive := map[string]func(*promise.Promise[int]) promise.Reflect{
		"Then": func(p *promise.Promise[int]) promise.Reflect {
			return promise.Then(p, func(i int) int {
				t.Error("must not run")
				return i
			})
		},
		"Then method": func(p *promise.Promise[int]) promise.Reflect {
			return p.Then(func(any) any {
				t.Error("must not run")
				return nil
			})
		},
		"Coerce": func(p *promise.Promise[int]) promise.Reflect {
			return promise.Coerce[any](p)
		},
		"chain": func(p *promise.Promise[int]) promise.Reflect {
			same := func(i int) int { return i }
			return promise.Then(promise.Then(promise.Then(p, same), same), same)
		},
	}
	for name, from := range derive {
		t.Run(name, func(t *testing.T) {
			p := pending(context.Background(), release)
			d := from(p)
			p.Cancel()
			canceled(t, p)
			canceled(t, d)
		})
		t.Run(name+" of a canceled one", func(t *testing.T) {
			p := pending(context.Background(), release)
			p.Cancel()
			canceled(t, from(p))
		})
	}

	t.Run("Catch sees it but cannot replace it", func(t *testing.T) {
		p := pending(context.Background(), release)
		seen := make(chan error, 1)
		d := promise.Catch(p, func(err error) error {
			seen <- err
			return errors.New("replaced")
		})
		p.Cancel()
		canceled(t, d)
		var ce promise.CanceledError
		assert.ErrorAs(t, <-seen, &ce)
	})

	t.Run("derived OnCancel runs", func(t *testing.T) {
		p := pending(context.Background(), release)
		d := promise.Then(p, func(i int) int { return i })
		ran := make(chan struct{})
		d.OnCancel(func() { close(ran) })
		p.Cancel()
		canceled(t, d)
		select {
		case <-ran:
		case <-time.After(2 * time.Second):
			t.Fatal("OnCancel did not run")
		}
	})

	t.Run("canceling a derived one leaves its source", func(t *testing.T) {
		open := make(chan struct{})
		p := pending(context.Background(), open)
		d := promise.Then(p, func(i int) int { return i })
		d.Cancel()
		canceled(t, d)
		close(open)
		v, err := p.Await()
		require.NoError(t, err)
		assert.Equal(t, 1, v)
	})
}

func TestCancelFromParentContext(t *testing.T) {
	release := make(chan struct{})
	defer close(release)

	cause := errors.New("shutting down")
	ctx, cancel := context.WithCancelCause(context.Background())
	p := pending(ctx, release)
	d := promise.Then(p, func(i int) int { return i })
	all := promise.All(ctx, p)
	watch := p.Context()
	cancel(cause)

	for _, x := range []promise.Reflect{p, d, all} {
		_, err := x.AwaitAny()
		assert.ErrorIs(t, err, cause)
	}
	<-watch.Done()
}

func TestPromiseContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	t.Run("done once canceled", func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		p := pending(ctx, release)
		watch := p.Context()
		require.NoError(t, watch.Err())
		p.Cancel()
		select {
		case <-watch.Done():
		case <-time.After(2 * time.Second):
			t.Fatal("context not done")
		}
		require.Error(t, p.Context().Err())
	})

	t.Run("not done once settled", func(t *testing.T) {
		open := make(chan struct{})
		close(open)
		p := pending(ctx, open)
		_, err := p.Await()
		require.NoError(t, err)
		p.Cancel()
		assert.NoError(t, p.Context().Err())
		v, err := promise.Then(p, func(i int) int { return i + 1 }).Await()
		require.NoError(t, err)
		assert.Equal(t, 2, v)
	})
}

func TestSettledPromisesAreNotRetained(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	heap := func() int64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	open := make(chan struct{})
	close(open)

	const count = 20000
	before := heap()
	for range count {
		p := pending(ctx, open)
		d := promise.Then(p, func(i int) int { return i })
		_, err := d.Await()
		require.NoError(t, err)
	}
	assert.Less(t, (heap()-before)/count, int64(40), "bytes per promise")
}

func TestCancelWithoutContext(t *testing.T) {
	t.Run("resolved", func(t *testing.T) {
		p := promise.Resolve(1)
		p.Cancel()
		v, err := p.Await()
		require.NoError(t, err)
		assert.Equal(t, 1, v)
	})

	t.Run("deferred", func(t *testing.T) {
		d := promise.Defer[int]()
		d.Promise().Cancel()
		canceled(t, d.Promise())
	})
}
