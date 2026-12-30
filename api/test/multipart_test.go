package test

import (
	"io"
	"strings"
	"testing"

	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/maps"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMultipartContentType(t *testing.T) {
	handler, err := setup.New().Specs(&api.MultipartMapper{}).Context()
	require.NoError(t, err)

	read := func(body string) (msg api.Message, err error) {
		msg, _, _, err = maps.Out[api.Message](handler,
			io.Reader(strings.NewReader(body)),
			maps.From("multipart/form-data", map[string]string{"boundary": "x"}))
		return msg, err
	}

	// Content-Type is optional, and text/plain when absent (RFC 7578).
	t.Run("absent", func(t *testing.T) {
		assert.NotPanics(t, func() {
			msg, err := read("--x\r\n" +
				"Content-Disposition: form-data; name=\"a\"\r\n\r\n" +
				"\r\n--x\r\n" +
				"Content-Disposition: form-data; name=\"b\"\r\n\r\n" +
				"2\r\n--x--\r\n")
			require.NoError(t, err)
			container, ok := msg.Payload.(api.PartContainer)
			require.True(t, ok)
			require.Len(t, container.Parts()["b"], 1)
			part := container.Parts()["b"][0]
			assert.Equal(t, "text/plain", part.MediaType())
		})
	})

	t.Run("malformed", func(t *testing.T) {
		assert.NotPanics(t, func() {
			_, err := read("--x\r\n" +
				"Content-Disposition: form-data; name=\"a\"\r\n" +
				"Content-Type: ;;\r\n\r\n1\r\n--x--\r\n")
			assert.ErrorContains(t, err, "invalid media type")
		})
	})
}

// form builds a multipart body with the boundary "x" from name, value pairs.
func form(fields ...string) string {
	var body strings.Builder
	for i := 0; i < len(fields); i += 2 {
		body.WriteString("--x\r\nContent-Disposition: form-data; name=\"" +
			fields[i] + "\"\r\n\r\n" + fields[i+1] + "\r\n")
	}
	body.WriteString("--x--\r\n")
	return body.String()
}

func TestMultipartMainPart(t *testing.T) {
	handler, err := setup.New(stdjson.Feature()).Specs(&api.MultipartMapper{}).Context()
	require.NoError(t, err)

	read := func(typ, body string) api.PartContainer {
		msg, _, _, err := maps.Out[api.Message](handler,
			io.Reader(strings.NewReader(body)),
			maps.From(typ, map[string]string{"boundary": "x"}))
		require.NoError(t, err)
		container, ok := msg.Payload.(api.PartContainer)
		require.True(t, ok)
		return container
	}

	t.Run("a form of plain fields has no main part", func(t *testing.T) {
		container := read("multipart/form-data", form("first", "Sam", "last", "Kerr"))
		assert.Nil(t, container.MainPart())
		assert.Len(t, container.Parts(), 2)
		require.Len(t, container.Parts()["first"], 1)
		body, err := io.ReadAll(container.Parts()["first"][0].Body().(io.Reader))
		require.NoError(t, err)
		assert.Equal(t, "Sam", string(body))
	})

	t.Run("the main field of a form, wherever it is", func(t *testing.T) {
		container := read("multipart/form-data", form("note", "hi", "main", ""))
		assert.NotNil(t, container.MainPart())
		assert.Len(t, container.Parts(), 1)
		assert.Contains(t, container.Parts(), "note")
	})

	t.Run("other multipart types start with the main part", func(t *testing.T) {
		container := read("multipart/mixed", form("a", "", "b", "2"))
		assert.NotNil(t, container.MainPart())
		assert.Len(t, container.Parts(), 1)
		assert.Contains(t, container.Parts(), "b")
	})
}
