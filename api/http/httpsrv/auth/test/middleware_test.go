package test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/miruken-go/miruken/v2/api/http/httpsrv"
	"github.com/miruken-go/miruken/v2/api/http/httpsrv/auth"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/login"
	"github.com/miruken-go/miruken/v2/security/password"
	"github.com/miruken-go/miruken/v2/security/principal"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/suite"
)

type MiddlewareTestSuite struct {
	suite.Suite
}

func (suite *MiddlewareTestSuite) Setup(specs ...any) *context.Context {
	ctx, _ := setup.New(password.Feature()).Specs(specs...).Context()
	return ctx
}

func (suite *MiddlewareTestSuite) TestHandler() {
	suite.Run("Authorize", func() {
		handler := httpsrv.Use(suite.Setup(),
			func(w http.ResponseWriter, _ *http.Request, sub security.Subject) {
				user, _ := principal.First[principal.User](sub)
				_, _ = fmt.Fprintf(w, "Hello %s", user)
			}, auth.WithFlow([]login.ModuleEntry{
				{Module: "login.pwd", Options: map[string]any{
					"credentials": map[string]any{
						"user": "password",
					},
				},
				}}).Basic())
		req := httptest.NewRequest(http.MethodGet, "http://hello.com", http.NoBody)
		req.SetBasicAuth("user", "password")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		resp := w.Result()
		suite.Equal(200, resp.StatusCode)
		body, _ := io.ReadAll(resp.Body)
		defer func() { _ = resp.Body.Close() }()
		suite.Equal("Hello user", string(body))
	})

	suite.Run("Anonymous", func() {
		handler := httpsrv.Use(suite.Setup(),
			func(w http.ResponseWriter, _ *http.Request, sub security.Subject) {
				_, ok := principal.First[principal.User](sub)
				suite.False(ok)
				_, _ = fmt.Fprint(w, "Hello World")
			}, auth.WithFlow([]login.ModuleEntry{
				{Module: "login.pwd", Options: map[string]any{
					"credentials": map[string]any{
						"user": "foo",
					},
				},
				}}).Basic())
		req := httptest.NewRequest(http.MethodGet, "http://hello.com", http.NoBody)
		req.SetBasicAuth("user", "password")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		resp := w.Result()
		suite.Equal(200, resp.StatusCode)
		body, _ := io.ReadAll(resp.Body)
		defer func() { _ = resp.Body.Close() }()
		suite.Equal("Hello World", string(body))
	})

	suite.Run("Deny", func() {
		handler := httpsrv.Use(suite.Setup(),
			func(w http.ResponseWriter, _ *http.Request, _ security.Subject) {
				_, _ = fmt.Fprint(w, "Hello World")
			}, auth.WithFlow([]login.ModuleEntry{
				{Module: "login.pwd", Options: map[string]any{
					"credentials": map[string]any{
						"user": "password",
					},
				},
				}}).Basic().Required())
		req := httptest.NewRequest(http.MethodGet, "http://hello.com", http.NoBody)
		req.SetBasicAuth("user", "foo")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		resp := w.Result()
		suite.Equal(401, resp.StatusCode)
	})
}

func TestMiddlewareTestSuite(t *testing.T) {
	suite.Run(t, new(MiddlewareTestSuite))
}
