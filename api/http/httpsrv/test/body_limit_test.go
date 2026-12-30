package test

import (
	"io"
	http2 "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/http/httpsrv"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A request body larger than the limit is refused.

// unsized hides the length of a body, so that it is sent in chunks.
type unsized struct{ io.Reader }

func TestRequestBodyLimit(t *testing.T) {
	// A message which is valid apart from its size.
	message := func(size int) string {
		const start = `{"payload":{"@type":"test.CreateTeam","name":"`
		const end = `"}}`
		return start + strings.Repeat("a", size-len(start)-len(end)) + end
	}
	const mb10 = 10 << 20

	limit := func(n int64) miruken.Builder {
		return miruken.Options(httpsrv.Options{MaxBodyBytes: n})
	}
	// narrow limits one endpoint from its middleware.
	narrow := httpsrv.MiddlewareFunc(func(
		_ http2.ResponseWriter, _ *http2.Request,
		h miruken.Handler, next func(miruken.Handler),
	) {
		next(miruken.BuildUp(h, limit(100)))
	})

	for name, c := range map[string]struct {
		options    []any
		middleware []any
		size       int
		status     int
	}{
		"at the default limit":   {size: mb10, status: 200},
		"over the default limit": {size: mb10 + 1, status: 413},
		"at a set limit": {
			options: []any{httpsrv.Options{MaxBodyBytes: 200}},
			size:    200, status: 200},
		"over a set limit": {
			options: []any{httpsrv.Options{MaxBodyBytes: 200}},
			size:    201, status: 413},
		"with no limit": {
			options: []any{httpsrv.Options{MaxBodyBytes: -1}},
			size:    mb10 + 1, status: 200},
		"over an endpoint's limit": {
			middleware: []any{narrow}, size: 101, status: 413},
	} {
		for _, chunked := range []bool{false, true} {
			if chunked {
				name += ", chunked"
			}
			t.Run(name, func(t *testing.T) {
				builder := setup.New(TestFeature, httpsrv.Feature(), stdjson.Feature()).
					Specs(&api.GoPolymorphism{})
				for _, o := range c.options {
					builder.Options(o)
				}
				ctx, err := builder.Context()
				require.NoError(t, err)
				srv := httptest.NewServer(httpsrv.API(ctx, c.middleware...))
				defer srv.Close()

				var body io.Reader = strings.NewReader(message(c.size))
				if chunked {
					body = unsized{body}
				}
				res, err := http2.Post(srv.URL+"/process", "application/json", body)
				require.NoError(t, err)
				defer func() { _ = res.Body.Close() }()
				assert.Equal(t, c.status, res.StatusCode)
			})
		}
	}
}
