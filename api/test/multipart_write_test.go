package test

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/creates"
	"github.com/miruken-go/miruken/v2/maps"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type (
	roundTripNote struct{ Text string }

	roundTripNotes struct{}
)

func (n *roundTripNotes) New(
	_ *struct {
		_ creates.It `key:"test.roundTripNote"`
	}, _ *creates.It,
) any {
	return new(roundTripNote)
}

// What is written as multipart reads back as the same parts.
func TestMultipartRoundTrip(t *testing.T) {
	handler, err := setup.New(stdjson.Feature()).
		Specs(&api.MultipartMapper{}, &api.GoPolymorphism{}, &roundTripNotes{}).
		Context()
	require.NoError(t, err)
	// The main part is rebuilt from the type named in it.
	polymorphic := miruken.BuildUp(handler, api.Polymorphic)

	for _, kind := range []string{"multipart/form-data", "multipart/mixed"} {
		t.Run(kind, func(t *testing.T) {
			var builder api.WritePartsBuilder
			builder.MediaType(kind)
			// Outside form-data the first part is read as the main one.
			builder.MainPart(builder.NewPart().
				MediaType("application/json").
				Body(&roundTripNote{"main"}).
				Build())
			builder.AddPart("notes", builder.NewPart().
				MediaType("text/plain").
				Filename("notes.txt").
				Metadata(map[string]any{"X-Origin": "test"}).
				Body(strings.NewReader("hello")).
				Build())
			container := builder.Build()

			format, err := api.ParseMediaType(container.MediaType(), maps.DirectionTo)
			require.NoError(t, err)
			var out bytes.Buffer
			writer := io.Writer(&out)
			_, _, err = maps.Into(polymorphic,
				api.Message{Payload: container}, &writer, format)
			require.NoError(t, err)

			from, err := api.ParseMediaType(container.MediaType(), maps.DirectionFrom)
			require.NoError(t, err)
			msg, _, _, err := maps.Out[api.Message](
				polymorphic, io.Reader(&out), from)
			require.NoError(t, err)

			parts, ok := msg.Payload.(api.PartContainer)
			require.True(t, ok)
			require.NotNil(t, parts.MainPart())
			assert.Equal(t, &roundTripNote{"main"}, parts.MainPart().Body())
			require.Len(t, parts.Parts()["notes"], 1)
			part := parts.Parts()["notes"][0]
			assert.Equal(t, "text/plain", part.MediaType())
			assert.Equal(t, "notes.txt", part.Filename())
			assert.Equal(t, "test", part.Metadata()["X-Origin"])
			body, err := io.ReadAll(part.Body().(io.Reader))
			require.NoError(t, err)
			assert.Equal(t, "hello", string(body))
		})
	}
}

// A main part is rebuilt from the type it names without the reader having to
// ask for polymorphism, and is never silently lost.
func TestMultipartMainPartType(t *testing.T) {
	handler, err := setup.New(stdjson.Feature()).
		Specs(&api.MultipartMapper{}, &api.GoPolymorphism{}, &roundTripNotes{}).
		Context()
	require.NoError(t, err)
	from, err := api.ParseMediaType(
		"multipart/form-data; boundary=b", maps.DirectionFrom)
	require.NoError(t, err)

	for body, want := range map[string]any{
		`{"@type":"test.roundTripNote","Text":"a"}`: &roundTripNote{"a"},
		`{"Text":"a"}`:  map[string]any{"Text": "a"},
		`{"value":"x"}`: map[string]any{"value": "x"},
	} {
		in := "--b\r\nContent-Disposition: form-data; name=\"main\"\r\n" +
			"Content-Type: application/json\r\n\r\n" + body + "\r\n--b--\r\n"
		msg, _, _, err := maps.Out[api.Message](
			handler, io.Reader(strings.NewReader(in)), from)
		require.NoError(t, err, body)
		parts, ok := msg.Payload.(api.PartContainer)
		require.True(t, ok, body)
		require.NotNil(t, parts.MainPart(), body)
		assert.Equal(t, want, parts.MainPart().Body(), body)
	}
}

func TestWritePartsMediaType(t *testing.T) {
	var builder api.WritePartsBuilder
	assert.Panics(t, func() { builder.MediaType(";") })

	for given, prefix := range map[string]string{
		"":                              "multipart/form-data; boundary=",
		"mixed":                         "multipart/mixed; boundary=",
		"multipart/related; boundary=b": "multipart/related; boundary=b",
	} {
		var b api.WritePartsBuilder
		if given != "" {
			b.MediaType(given)
		}
		assert.True(t, strings.HasPrefix(b.Build().MediaType(), prefix), given)
	}
}
