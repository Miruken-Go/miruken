package test

import (
	"io"
	"strings"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/maps"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

// Decoding reads untrusted input, so it may reject it but must not panic.
// The seeds run with the other tests; "make fuzz" searches for more.

func fuzzHandler(f *testing.F) miruken.Handler {
	f.Helper()
	handler, err := setup.New(stdjson.Feature()).
		Specs(&api.MultipartMapper{}, &api.GoPolymorphism{}).
		Context()
	require.NoError(f, err)
	return handler
}

func FuzzDecodeMessage(f *testing.F) {
	handler := fuzzHandler(f)
	for _, seed := range []string{
		``, `{`, `null`, `[]`, `1`, `"x"`, `{}`,
		`{"payload":null}`,
		`{"payload":{}}`,
		`{"payload":{"@type":"test.Missing"}}`,
		`{"payload":{"@type":1}}`,
		`{"payload":{"@type":"api.ConcurrentBatch","requests":[null]}}`,
		`{"payload":[{"@type":"api.Published"}]}`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(_ *testing.T, body string) {
		_, _, _, _ = maps.Out[api.Message](
			handler, io.Reader(strings.NewReader(body)), api.FromJSON)
	})
}

func FuzzReadMultipart(f *testing.F) {
	handler := fuzzHandler(f)
	part := "--b\r\nContent-Type: application/json\r\n" +
		"Content-Disposition: form-data; name=\"main\"\r\n\r\n{}\r\n--b--\r\n"
	for _, seed := range []struct{ typ, body string }{
		{"multipart/form-data; boundary=b", part},
		{"multipart/related; boundary=b; start=x", part},
		{"multipart/mixed; boundary=b", "--b\r\n\r\n\r\n--b--\r\n"},
		{"multipart/mixed; boundary=b", "--b\r\nContent-Type: ;\r\n\r\nx\r\n--b--\r\n"},
		{"multipart/mixed", ""},
		{"multipart/form-data; boundary=\"\"", "--\r\n"},
	} {
		f.Add(seed.typ, seed.body)
	}
	f.Fuzz(func(_ *testing.T, typ, body string) {
		format, err := api.ParseMediaType(typ, maps.DirectionFrom)
		if err != nil {
			return
		}
		_, _, _, _ = maps.Out[api.Message](
			handler, io.Reader(strings.NewReader(body)), format)
	})
}
