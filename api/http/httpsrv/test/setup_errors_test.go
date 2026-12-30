package test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api/http/httpsrv"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Mistakes are found when the server is built, and settings are honoured.

type (
	// seHandler has a method which is not a handler ahead of the one which is.
	seHandler struct{}

	seNoHandler struct{}

	seUnregistered struct{}
)

func (*seHandler) Add(int, int) {}

func (*seHandler) Serve(w http.ResponseWriter, _ *http.Request, g *adGreeting) {
	adWrite(w, g.text)
}

func (*seNoHandler) Add(int, int) {}

func (*seUnregistered) ServeHTTP(http.ResponseWriter, *http.Request) {}

func TestServerConfig(t *testing.T) {
	assert.Panics(t, func() { httpsrv.New(nil, nil) })

	s := httpsrv.New(http.NotFoundHandler(), nil)
	assert.Equal(t, ":8080", s.Addr)
	assert.Equal(t, 2*time.Second, s.WriteTimeout)

	s = httpsrv.New(http.NotFoundHandler(), &httpsrv.Config{
		Addr: ":1", ReadTimeout: time.Minute, MaxHeaderBytes: 5,
	})
	assert.Equal(t, ":1", s.Addr)
	assert.Equal(t, time.Minute, s.ReadTimeout)
	assert.Equal(t, 5, s.MaxHeaderBytes)

	// An address which cannot be listened on shows whose was used.
	done := make(chan error, 1)
	go func() {
		done <- httpsrv.ListenAndServe(
			http.NotFoundHandler(), &httpsrv.Config{Addr: "127.0.0.1:-1"})
	}()
	select {
	case err := <-done:
		assert.ErrorContains(t, err, "-1")
	case <-time.After(2 * time.Second):
		t.Fatal("ListenAndServe ignored the configured address")
	}
}

func TestIncompatibleHandlers(t *testing.T) {
	ctx, err := setup.New().Context()
	require.NoError(t, err)
	for name, handler := range map[string]any{
		"not a function":  42,
		"one argument":    func(http.ResponseWriter) {},
		"wrong arguments": func(int, int) {},
		"wrong order":     func(*http.Request, http.ResponseWriter) {},
		"returns a value": func(http.ResponseWriter, *http.Request) int { return 0 },
	} {
		assert.Panics(t, func() { httpsrv.Use(ctx, handler) }, name)
	}
	for name, middleware := range map[string]any{
		"not a function":  42,
		"wrong arguments": func(int, int) {},
		"next after a dependency": func(
			http.ResponseWriter, *http.Request,
			*adGreeting, func(miruken.Handler),
		) {
		},
	} {
		assert.Panics(t, func() { httpsrv.Pipe(middleware) }, name)
	}
	assert.Panics(t, func() { httpsrv.H[seNoHandler]() })
	assert.Panics(t, func() { httpsrv.H[*seNoHandler]() })
	assert.Panics(t, func() { httpsrv.M[*seNoHandler]() })
}

func serveOnce(h http.Handler) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	return w
}

func TestResolvedHandlers(t *testing.T) {
	ctx, err := setup.New().Specs(&seHandler{}, &adSync{}).Context()
	require.NoError(t, err)

	// The method which is a handler is found among the others.
	w := serveOnce(httpsrv.Use(ctx, httpsrv.H[*seHandler]()))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "hello", w.Body.String())

	// Values given to H are available to what is resolved.
	w = serveOnce(httpsrv.Use(ctx,
		httpsrv.H[*seHandler](&adGreeting{"given"})))
	assert.Equal(t, http.StatusOK, w.Code)

	w = serveOnce(httpsrv.Use(ctx, httpsrv.H[*seUnregistered](),
		httpsrv.M[*adDynMiddleware]()))
	assert.Equal(t, http.StatusInternalServerError, w.Code)

	w = serveOnce(httpsrv.Use(ctx,
		func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "not reached")
		},
		httpsrv.M[*adDynMiddleware](provides.With(1))))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}
