package test

import (
	"errors"
	http2 "net/http"
	"net/http/httptest"
	"testing"

	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/http/httpsrv"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/creates"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A client must not be told the details of a panic.

type (
	Explode struct{ How string }

	exploder struct{}
)

func (e *exploder) Explode(
	_ *handles.It, explode *Explode,
) (*promise.Promise[any], error) {
	switch explode.How {
	case "nil":
		var p *Explode
		return nil, errors.New(p.How)
	case "value":
		panic("secret-value")
	case "async":
		return promise.Resolve(1).Then(func(any) any {
			panic("secret-value")
		}), nil
	}
	return nil, errors.New("an ordinary failure")
}

func (e *exploder) New(
	_ *struct {
		_ creates.It `key:"test.Explode"`
		_ creates.It `key:"test.Unbuildable"`
	}, create *creates.It,
) any {
	if create.Key() == "test.Unbuildable" {
		panic("secret-value")
	}
	return new(Explode)
}

func TestPolyHandlerHidesPanics(t *testing.T) {
	ctx, err := setup.New(TestFeature, httpsrv.Feature(), stdjson.Feature()).
		Specs(&api.GoPolymorphism{}, &exploder{}).
		Context()
	require.NoError(t, err)
	srv := httptest.NewServer(httpsrv.API(ctx))
	defer srv.Close()

	explode := func(how string) string {
		return `{"@type":"test.Explode","how":"` + how + `"}`
	}
	post := func(t *testing.T, payload string) (int, string) {
		t.Helper()
		return request(t, http2.MethodPost, srv.URL+"/process",
			"application/json", `{"payload":`+payload+`}`)
	}

	for name, payload := range map[string]string{
		"a runtime error": explode("nil"),
		"a value":         explode("value"),
		"in a promise":    explode("async"),
		"while decoding":  `{"@type":"test.Unbuildable"}`,
		"inside a batch": `{"@type":"json.Sequential","@values":[` +
			explode("value") + `]}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, body := post(t, payload)
			assert.NotContains(t, body, "secret-value")
			assert.NotContains(t, body, "nil pointer")
			assert.Contains(t, body, "internal server error")
		})
	}

	t.Run("an ordinary error is still sent", func(t *testing.T) {
		code, body := post(t, explode("error"))
		assert.Equal(t, http2.StatusInternalServerError, code)
		assert.Contains(t, body, "an ordinary failure")
	})

	t.Run("malformed JSON is the client's mistake", func(t *testing.T) {
		code, body := post(t, "{")
		assert.Equal(t, http2.StatusBadRequest, code, body)
	})
}
