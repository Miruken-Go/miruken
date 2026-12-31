package test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/miruken-go/miruken/v2/api/http/httpsrv"
	"github.com/miruken-go/miruken/v2/api/http/httpsrv/auth"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/login"
	"github.com/miruken-go/miruken/v2/security/password"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

// Work which keeps the subject must still see it after the request logs out.
func TestSubjectIsUnchangedByLogout(t *testing.T) {
	ctx, err := setup.New(password.Feature()).Context()
	require.NoError(t, err)

	var kept security.Subject
	var principals []security.Principal
	var credentials []any
	handler := httpsrv.Use(ctx,
		func(_ http.ResponseWriter, _ *http.Request, subject security.Subject) {
			kept = subject
			principals = append(principals, subject.Principals()...)
			credentials = append(credentials, subject.Credentials()...)
		},
		auth.WithFlow([]login.ModuleEntry{{Module: "login.pwd", Options: map[string]any{
			"credentials": map[string]any{"user": "password"},
		}}}).Basic())

	req := httptest.NewRequest(http.MethodGet, "http://hello.com", http.NoBody)
	req.SetBasicAuth("user", "password")
	handler.ServeHTTP(httptest.NewRecorder(), req)

	require.NotEmpty(t, principals)
	require.Never(t, func() bool {
		return len(kept.Principals()) != len(principals) ||
			len(kept.Credentials()) != len(credentials)
	}, 100*time.Millisecond, 5*time.Millisecond, "the subject was changed")
}
