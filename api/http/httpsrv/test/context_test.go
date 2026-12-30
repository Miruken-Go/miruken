package test

import (
	"context"
	"io"
	http2 "net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/http"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// How handlers and the framework see Go's context.Context.

type (
	ctxKey struct{}

	askContext struct {
		got context.Context //nolint:containedctx // records what was given
	}

	askDependency struct{ got any }

	fromContext struct{ value any }

	cancelNow struct {
		cancel context.CancelFunc
		runs   *atomic.Int32
	}

	contextHandler struct{}

	contextSupplier struct{}
)

//nolint:revive // handler parameter order
func (h *contextHandler) Ask(
	_ *handles.It, ask *askContext, ctx context.Context,
) {
	ask.got = ctx
}

func (h *contextHandler) AskDependency(
	_ *handles.It, ask *askDependency, dep *fromContext,
) {
	ask.got = dep.value
}

func (h *contextHandler) Cancel(
	_ *handles.It, c cancelNow,
) {
	c.runs.Add(1)
	c.cancel()
}

//nolint:revive // handler parameter order
func (h *contextHandler) New(
	_ *provides.It, ctx context.Context,
) *fromContext {
	return &fromContext{ctx.Value(ctxKey{})}
}

func (s *contextSupplier) Supply(_ *provides.It) context.Context {
	return context.WithValue(context.Background(), ctxKey{}, "provided")
}

func withValue(value string) context.Context {
	return context.WithValue(context.Background(), ctxKey{}, value)
}

func contextSetup(t *testing.T, specs ...any) miruken.Handler {
	t.Helper()
	handler, err := setup.New(http.Feature(), stdjson.Feature()).
		Specs(&api.GoPolymorphism{}, &contextHandler{}).
		Specs(specs...).
		Context()
	require.NoError(t, err)
	return handler
}

func TestContextDependency(t *testing.T) {
	handler := contextSetup(t)

	t.Run("background when none is supplied", func(t *testing.T) {
		ask := &askContext{}
		_, err := miruken.Command(handler, ask)
		require.NoError(t, err)
		assert.Equal(t, context.Background(), ask.got)

		dep := &askDependency{}
		_, err = miruken.Command(handler, dep)
		require.NoError(t, err)
		assert.Nil(t, dep.got)
	})

	t.Run("the nearest supplied one", func(t *testing.T) {
		h := miruken.BuildUp(handler,
			provides.With(withValue("far")),
			provides.With(withValue("near")))

		ask := &askContext{}
		_, err := api.Post(h, ask)
		require.NoError(t, err)
		assert.Equal(t, "near", ask.got.Value(ctxKey{}))

		dep := &askDependency{}
		_, err = api.Post(h, dep)
		require.NoError(t, err)
		assert.Equal(t, "near", dep.got)
	})

	t.Run("one from a provider", func(t *testing.T) {
		ask := &askContext{}
		_, err := miruken.Command(contextSetup(t, &contextSupplier{}), ask)
		require.NoError(t, err)
		assert.Equal(t, "provided", ask.got.Value(ctxKey{}))
	})
}

func TestRouterCancelsRequest(t *testing.T) {
	arrived, aborted := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http2.HandlerFunc(
		func(_ http2.ResponseWriter, r *http2.Request) {
			// Reading the body lets the server notice a disconnect.
			_, _ = io.Copy(io.Discard, r.Body)
			close(arrived)
			select {
			case <-r.Context().Done():
				close(aborted)
			case <-time.After(3 * time.Second):
			}
		}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handler := miruken.BuildUp(contextSetup(t), provides.With(ctx))

	_, pr, err := api.Send[any](handler, api.RouteTo(askContext{}, srv.URL))
	require.NoError(t, err)
	require.NotNil(t, pr)

	<-arrived
	cancel()

	_, err = pr.Await()
	require.ErrorIs(t, err, context.Canceled)
	select {
	case <-aborted:
	case <-time.After(2 * time.Second):
		t.Fatal("the request was not aborted")
	}
}

func TestSequentialStopsWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handler := miruken.BuildUp(contextSetup(t), provides.With(ctx))

	var runs atomic.Int32
	_, err := api.Sequential(handler,
		cancelNow{cancel, &runs},
		cancelNow{cancel, &runs},
	).Await()

	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, int32(1), runs.Load())
}
