package test

import (
	"errors"
	"io"
	http2 "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/http/httpsrv"
	"github.com/miruken-go/miruken/v2/api/http/httpsrv/auth"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/creates"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/security/authorizes"
	"github.com/miruken-go/miruken/v2/security/login"
	"github.com/miruken-go/miruken/v2/security/password"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/miruken-go/miruken/v2/validates"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The status and format of a response follow from what happened and from
// what the client asked for.

type (
	Ask struct{ For string }

	Nobody struct{}

	Guarded struct{}

	answerer struct{}
)

func (a *answerer) Ask(_ *handles.It, ask *Ask) (any, error) {
	switch ask.For {
	case "invalid":
		outcome := &validates.Outcome{}
		outcome.AddError("For", errors.New("is wrong"))
		return nil, outcome
	case "content":
		var part api.PartBuilder
		return part.MediaType("application/json").
			Metadata(map[string]any{"X-Answer": "yes"}).
			Body(&TeamData{Name: "content answer"}).
			Build(), nil
	case "bad content":
		var part api.PartBuilder
		return part.MediaType(";").Body("x").Build(), nil
	case "unwritable":
		var part api.PartBuilder
		return part.MediaType("text/nothing").Body(1).Build(), nil
	}
	return &TeamData{ID: 1, Name: "answer"}, nil
}

func (a *answerer) Guarded(
	_ *struct {
		handles.It
		authorizes.Required
	}, _ *Guarded,
) {
}

func (a *answerer) New(
	_ *struct {
		_ creates.It `key:"test.Ask"`
		_ creates.It `key:"test.Nobody"`
		_ creates.It `key:"test.Guarded"`
	}, create *creates.It,
) any {
	switch create.Key() {
	case "test.Nobody":
		return new(Nobody)
	case "test.Guarded":
		return new(Guarded)
	}
	return new(Ask)
}

func answerServer(t *testing.T) *httptest.Server {
	t.Helper()
	ctx, err := setup.New(
		httpsrv.Feature(), stdjson.Feature(), password.Feature(), auth.Feature()).
		Specs(&api.GoPolymorphism{}, &answerer{}).
		Context()
	require.NoError(t, err)
	flow := login.Flow{{
		Module:  "login.pwd",
		Options: map[string]any{"credentials": map[string]any{"bob": "secret"}},
	}}
	srv := httptest.NewServer(httpsrv.API(ctx, auth.WithFlow(flow).Basic()))
	t.Cleanup(srv.Close)
	return srv
}

func TestPolyHandlerResponses(t *testing.T) {
	srv := answerServer(t)

	send := func(t *testing.T, payload, accept, user string) (int, http2.Header, string) {
		t.Helper()
		req, err := http2.NewRequest(http2.MethodPost, srv.URL+"/process",
			strings.NewReader(`{"payload":`+payload+`}`))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		if user != "" {
			req.SetBasicAuth(user, "secret")
		}
		res, err := http2.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		return res.StatusCode, res.Header, string(body)
	}

	ask := func(what string) string {
		return `{"@type":"test.Ask","for":"` + what + `"}`
	}

	for name, c := range map[string]struct {
		payload, accept, user string
		status                int
		contentType, contains string
	}{
		"an answer": {payload: ask(""), status: 200,
			contentType: "application/json", contains: "answer"},
		"the accepted type": {payload: ask(""), accept: "application/json",
			status: 200, contentType: "application/json", contains: "answer"},
		"any type": {payload: ask(""), accept: "*/*", status: 200,
			contentType: "application/json", contains: "answer"},
		"any subtype": {payload: ask(""), accept: "application/*", status: 200,
			contentType: "application/json", contains: "answer"},
		"the first type which can be written": {payload: ask(""),
			accept: "text/nothing, application/json", status: 200,
			contentType: "application/json", contains: "answer"},
		"no type which can be written": {payload: ask(""),
			accept: "text/nothing", status: 406},
		"none of several": {payload: ask(""),
			accept: "text/nothing, image/nothing", status: 406},
		"a validation failure": {payload: ask("invalid"), status: 422,
			contains: "is wrong"},
		"nothing handles it": {payload: `{"@type":"test.Nobody"}`, status: 404},
		"an unknown type": {payload: `{"@type":"test.Missing"}`, status: 400,
			contains: "test.Missing"},
		"an empty type": {payload: `{"@type":""}`, status: 400,
			contains: "empty type id"},
		"not signed in": {payload: `{"@type":"test.Guarded"}`, status: 401},
		"signed in but not allowed": {payload: `{"@type":"test.Guarded"}`,
			user: "bob", status: 403},
		"content with its own type": {payload: ask("content"), status: 200,
			contentType: "application/json", contains: "content answer"},
		"content with a bad type": {payload: ask("bad content"), status: 500},
		"content which cannot be written": {payload: ask("unwritable"),
			status: 406},
	} {
		t.Run(name, func(t *testing.T) {
			status, header, body := send(t, c.payload, c.accept, c.user)
			assert.Equal(t, c.status, status, body)
			if c.contentType != "" {
				assert.Contains(t, header.Get("Content-Type"), c.contentType)
			}
			assert.Contains(t, body, c.contains)
		})
	}

	t.Run("content sends its metadata as headers", func(t *testing.T) {
		_, header, _ := send(t, ask("content"), "", "")
		assert.Equal(t, "yes", header.Get("X-Answer"))
	})
}

// A request which cannot be decoded does not change how later ones are, even
// when it is the first the server receives.
func TestPolyHandlerAfterABadFirstRequest(t *testing.T) {
	srv := answerServer(t)
	const post, json = http2.MethodPost, "application/json"
	good := `{"payload":{"@type":"test.Ask"}}`

	code, body := request(t, post, srv.URL+"/process", json,
		`{"payload":{"@type":"test.Missing"}}`)
	assert.Equal(t, http2.StatusBadRequest, code, body)
	for range 2 {
		code, body = request(t, post, srv.URL+"/process", json, good)
		assert.Equal(t, http2.StatusOK, code, body)
	}
}
