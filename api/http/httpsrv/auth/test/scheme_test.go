package test

import (
	"bytes"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/miruken-go/miruken/v2/api/http/httpsrv"
	"github.com/miruken-go/miruken/v2/api/http/httpsrv/auth"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/login"
	"github.com/miruken-go/miruken/v2/security/password"
	"github.com/miruken-go/miruken/v2/security/principal"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// serve runs a request through middleware and reports who got through.
func serve(
	t *testing.T,
	middleware any,
	prepare func(*http.Request),
) (*httptest.ResponseRecorder, *string) {
	t.Helper()
	ctx, err := setup.New(password.Feature(), auth.Feature()).Context()
	require.NoError(t, err)
	var reached *string
	handler := httpsrv.Use(ctx,
		func(_ http.ResponseWriter, _ *http.Request, sub security.Subject) {
			user, _ := principal.First[principal.User](sub)
			name := user.Name()
			reached = &name
		}, middleware)
	req := httptest.NewRequest(http.MethodGet, "http://hello.com", http.NoBody)
	if prepare != nil {
		prepare(req)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w, reached
}

func users(credentials map[string]any) login.Flow {
	return login.Flow{{
		Module:  "login.pwd",
		Options: map[string]any{"credentials": credentials},
	}}
}

func basic(user, pass string) func(*http.Request) {
	return func(r *http.Request) { r.SetBasicAuth(user, pass) }
}

func header(value string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", value) }
}

func TestAuthenticationSchemes(t *testing.T) {
	flow := users(map[string]any{"user": "password"})

	t.Run("no credentials are anonymous", func(t *testing.T) {
		res, who := serve(t, auth.WithFlow(flow).Basic(), nil)
		assert.Equal(t, http.StatusOK, res.Code)
		require.NotNil(t, who)
		assert.Empty(t, *who)
	})

	t.Run("no credentials when required", func(t *testing.T) {
		res, who := serve(t, auth.WithFlow(flow).Basic().Required(), nil)
		assert.Equal(t, http.StatusUnauthorized, res.Code)
		assert.Nil(t, who)
	})

	t.Run("credentials of another scheme are ignored", func(t *testing.T) {
		res, who := serve(t,
			auth.WithFlow(flow).Basic().Required(), header("Bearer abc"))
		assert.Equal(t, http.StatusUnauthorized, res.Code)
		assert.Nil(t, who)

		res, who = serve(t,
			auth.WithFlow(flow).Bearer().Required(), basic("user", "password"))
		assert.Equal(t, http.StatusUnauthorized, res.Code)
		assert.Nil(t, who)
	})

	t.Run("bearer token without a password is not authenticated", func(t *testing.T) {
		res, who := serve(t,
			auth.WithFlow(flow).Bearer().Required(), header("Bearer user"))
		assert.Equal(t, http.StatusUnauthorized, res.Code)
		assert.Nil(t, who)
		assert.Contains(t, res.Header().Get("WWW-Authenticate"), "Bearer")
	})

	t.Run("a failed login challenges in its realm", func(t *testing.T) {
		broken := login.Flow{{Module: "login.missing"}}
		for scheme, c := range map[string]struct {
			middleware any
			prepare    func(*http.Request)
		}{
			`Basic realm="shop"`:  {auth.WithFlow(broken).BasicInRealm("shop"), basic("a", "b")},
			`Bearer realm="shop"`: {auth.WithFlow(broken).BearerInRealm("shop"), header("Bearer x")},
		} {
			res, who := serve(t, c.middleware, c.prepare)
			assert.Equal(t, http.StatusUnauthorized, res.Code)
			assert.Nil(t, who)
			assert.Contains(t, res.Header().Get("WWW-Authenticate"), scheme)
		}
	})

	t.Run("the first flow which authenticates wins", func(t *testing.T) {
		middleware := auth.WithFlow(users(map[string]any{"a": "1"})).Basic().
			WithFlow(users(map[string]any{"b": "2"})).Basic().Required()
		res, who := serve(t, middleware, basic("b", "2"))
		assert.Equal(t, http.StatusOK, res.Code)
		require.NotNil(t, who)
		assert.Equal(t, "b", *who)
	})

	t.Run("why a login failed is logged, not sent", func(t *testing.T) {
		var logged bytes.Buffer
		log.SetOutput(&logged)
		t.Cleanup(func() { log.SetOutput(os.Stderr) })
		broken := login.Flow{{Module: "login.missing"}}
		res, _ := serve(t, auth.WithFlow(broken).Basic(), basic("a", "b"))
		assert.NotContains(t,
			res.Header().Get("WWW-Authenticate"), "unhandled")
		assert.Contains(t, logged.String(), "unhandled")
	})

	t.Run("misconfiguration panics", func(t *testing.T) {
		assert.Panics(t, func() { auth.WithFlow(nil) })
		assert.Panics(t, func() { auth.WithFlowAlias("") })
		assert.Panics(t, func() { auth.WithFlowAlias("x").Scheme(nil) })
	})
}

func TestWriteWWWAuthenticateHeader(t *testing.T) {
	write := func(realm string, params map[string]string, err error) string {
		w := httptest.NewRecorder()
		auth.WriteWWWAuthenticateHeader(w, "Basic", realm, params, err)
		return w.Header().Get("WWW-Authenticate")
	}

	assert.Equal(t, "Basic", write("", nil, nil))
	assert.Equal(t, `Basic realm="r", charset="UTF-8"`,
		write("r", map[string]string{"charset": "UTF-8"}, nil))
	// Why authentication failed is not disclosed.
	const failed = `Basic error_description="authentication failed"`
	assert.Equal(t, failed,
		write("", nil, login.Error{Cause: errors.New("no user bob")}))
	assert.Equal(t, failed, write("", nil, login.Error{}))
	assert.Equal(t, failed, write("", nil, errors.New("plain")))
	assert.Equal(t, `Basic error_description="mine"`,
		write("", map[string]string{"error_description": "mine"},
			errors.New("ignored")))

	// Values cannot break out of their quotes.
	assert.Equal(t, `Basic realm="a\"b\\c", x="d\"e"`,
		write(`a"b\c`, map[string]string{"x": `d"e`}, nil))

	assert.Panics(t, func() {
		auth.WriteWWWAuthenticateHeader(httptest.NewRecorder(), "", "", nil, nil)
	})
}
