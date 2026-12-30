package test

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api/http/httpsrv"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every shape of handler and middleware has finished by the time the response
// is sent, however its dependencies are resolved.

type (
	adGreeting struct{ text string }

	adSync  struct{}
	adAsync struct{}

	adDynHandler    struct{}
	adDynMiddleware struct{}
)

func (*adSync) Greeting(_ *provides.It) *adGreeting {
	return &adGreeting{"hello"}
}

func (*adAsync) Greeting(_ *provides.It) *promise.Promise[*adGreeting] {
	return promise.Then(promise.Resolve(0), func(int) *adGreeting {
		time.Sleep(20 * time.Millisecond)
		return &adGreeting{"hello"}
	})
}

func adWrite(w http.ResponseWriter, text string) { _, _ = io.WriteString(w, text) }

func (adDynHandler) Handle(
	w http.ResponseWriter,
	_ *http.Request,
	g *adGreeting,
) {
	adWrite(w, g.text)
}

func (adDynMiddleware) Wrap(
	w http.ResponseWriter,
	_ *http.Request,
	n func(miruken.Handler),
	g *adGreeting,
) {
	adWrite(w, g.text+" ")
	n(nil)
}

func TestAsyncDependencies(t *testing.T) {
	end := func(w http.ResponseWriter, _ *http.Request) { adWrite(w, "end") }

	cases := map[string]struct {
		handler    any
		middleware []any
		want       string
	}{
		"function handler": {
			handler: func(w http.ResponseWriter, _ *http.Request, g *adGreeting) {
				adWrite(w, g.text)
			},
			want: "hello",
		},
		"dynamic handler": {handler: httpsrv.H[*adDynHandler](), want: "hello"},
		"function middleware": {
			handler: end,
			middleware: []any{func(
				w http.ResponseWriter, _ *http.Request,
				n func(miruken.Handler), g *adGreeting,
			) {
				adWrite(w, g.text+" ")
				n(nil)
			}},
			want: "hello end",
		},
		"dynamic middleware": {
			handler:    end,
			middleware: []any{httpsrv.M[*adDynMiddleware]()},
			want:       "hello end",
		},
	}

	for kind, provider := range map[string]any{
		"sync": &adSync{}, "async": &adAsync{},
	} {
		ctx, err := setup.New().
			Specs(provider, &adDynHandler{}, &adDynMiddleware{}).
			Context()
		require.NoError(t, err)
		for name, c := range cases {
			t.Run(kind+" "+name, func(t *testing.T) {
				server := httptest.NewServer(
					httpsrv.Use(ctx, c.handler, c.middleware...))
				defer server.Close()
				res, err := http.Get(server.URL)
				require.NoError(t, err)
				defer func() { _ = res.Body.Close() }()
				body, err := io.ReadAll(res.Body)
				require.NoError(t, err)
				assert.Equal(t, http.StatusOK, res.StatusCode)
				assert.Equal(t, c.want, string(body))
			})
		}
	}
}

// A failure is answered with 500, and why is logged.
func TestHandlerFailures(t *testing.T) {
	ctx, err := setup.New().Specs(&adAsync{}).Context()
	require.NoError(t, err)

	type missing struct{}
	for name, c := range map[string]struct {
		handler    any
		middleware []any
		logged     string
	}{
		"panic after waiting": {
			handler: func(http.ResponseWriter, *http.Request, *adGreeting) {
				panic("broken handler")
			},
			logged: "broken handler",
		},
		"missing dependency": {
			handler: func(http.ResponseWriter, *http.Request, *missing) {},
			logged:  "missing",
		},
		"middleware panic after waiting": {
			handler: func(http.ResponseWriter, *http.Request) {},
			middleware: []any{func(
				http.ResponseWriter, *http.Request,
				func(miruken.Handler), *adGreeting,
			) {
				panic("broken middleware")
			}},
			logged: "broken middleware",
		},
	} {
		t.Run(name, func(t *testing.T) {
			var logged bytes.Buffer
			log.SetOutput(&logged)
			t.Cleanup(func() { log.SetOutput(os.Stderr) })
			w := httptest.NewRecorder()
			httpsrv.Use(ctx, c.handler, c.middleware...).ServeHTTP(
				w, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
			assert.Equal(t, http.StatusInternalServerError, w.Code)
			assert.Empty(t, w.Body.String())
			assert.Contains(t, logged.String(), c.logged)
		})
	}
}
