package test

import (
	"io"
	http2 "net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/http/httpsrv"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// How the HTTP server answers requests it is sent directly.

var teamListeners atomic.Int32

type (
	firstTeamListener  struct{}
	secondTeamListener struct{}
)

func (l *firstTeamListener) Created(_ *handles.It, _ *TeamCreated) {
	teamListeners.Add(1)
}

func (l *secondTeamListener) Created(_ *handles.It, _ *TeamCreated) {
	teamListeners.Add(1)
}

func polyServer(t *testing.T) *httptest.Server {
	t.Helper()
	ctx, err := setup.New(TestFeature, httpsrv.Feature(), stdjson.Feature()).
		Specs(&api.GoPolymorphism{}, &firstTeamListener{}, &secondTeamListener{}).
		Context()
	require.NoError(t, err)
	srv := httptest.NewServer(httpsrv.API(ctx))
	t.Cleanup(func() {
		srv.Close()
		ctx.End(nil)
	})
	return srv
}

func request(
	t *testing.T, method, url, contentType, body string,
) (int, string) {
	t.Helper()
	req, err := http2.NewRequest(method, url, strings.NewReader(body))
	require.NoError(t, err)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := http2.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return res.StatusCode, string(b)
}

func TestPolyHandlerPublish(t *testing.T) {
	srv := polyServer(t)
	const post, json = http2.MethodPost, "application/json"

	teamListeners.Store(0)
	code, body := request(t, post, srv.URL+"/publish", json,
		`{"payload":{"@type":"test.TeamCreated","team":{"id":1}}}`)
	assert.Equal(t, http2.StatusOK, code, body)
	assert.Equal(t, int32(2), teamListeners.Load(), "every listener")

	code, body = request(t, post, srv.URL+"/publish", json,
		`{"payload":{"@type":"test.TeamData","id":1}}`)
	assert.Equal(t, http2.StatusOK, code, "no listeners is fine: "+body)
}

func TestPolyHandlerRejects(t *testing.T) {
	srv := polyServer(t)
	const post, json = http2.MethodPost, "application/json"

	for name, c := range map[string]struct {
		method, path, contentType, body string
		status                          int
	}{
		"a GET":                            {http2.MethodGet, "/process", json, "", 405},
		"no content type":                  {post, "/process", "", "{}", 400},
		"a bad content type":               {post, "/process", ";", "{}", 415},
		"an unknown type":                  {post, "/process", "text/unknown", "{}", 415},
		"an unknown path":                  {post, "/other", json, "{}", 404},
		"a path that only starts like one": {post, "/processor", json, "{}", 404},
		"no payload":                       {post, "/process", json, "{}", 400},
	} {
		t.Run(name, func(t *testing.T) {
			code, _ := request(t, c.method, srv.URL+c.path, c.contentType, c.body)
			assert.Equal(t, c.status, code)
		})
	}
}
