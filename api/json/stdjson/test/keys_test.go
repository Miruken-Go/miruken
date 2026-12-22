package test

import (
	"testing"

	"github.com/miruken-go/miruken"
	"github.com/miruken-go/miruken/api"
	"github.com/miruken-go/miruken/api/json/stdjson"
	"github.com/miruken-go/miruken/context"
	"github.com/miruken-go/miruken/maps"
	"github.com/miruken-go/miruken/setup"
	"github.com/stretchr/testify/require"
)

func newHandler() *context.Context {
	ctx, _ := setup.New(TestFeature, stdjson.Feature()).
		Specs(&api.GoPolymorphism{}).
		Context()
	return ctx
}

type notes struct {
	FirstName string
	Tags      []string
	Extra     map[string]string
}

func TestCamelCaseOnlyRenamesMembers(t *testing.T) {
	// The value looks like a member ("Key":) but is data, so it must survive.
	n := notes{FirstName: `"Key": 1`, Tags: []string{"A_b"}}
	b, _, _, err := maps.Out[[]byte](
		miruken.BuildUp(newHandler(), stdjson.CamelCase), n, api.ToJson)
	require.NoError(t, err)
	require.JSONEq(t, `{"firstName":"\"Key\": 1","tags":["A_b"],"extra":null}`, string(b))
}

func TestCamelCaseRoundTrips(t *testing.T) {
	handler := miruken.BuildUp(newHandler(), stdjson.CamelCase)
	in := notes{FirstName: "Ada", Tags: []string{"x"}}
	b, _, _, err := maps.Out[[]byte](handler, in, api.ToJson)
	require.NoError(t, err)
	out, _, _, err := maps.Out[notes](handler, b, api.FromJson)
	require.NoError(t, err)
	require.Equal(t, in, out)
}

func TestNilSliceAndMapRoundTrip(t *testing.T) {
	handler := newHandler()
	b, _, _, err := maps.Out[[]byte](handler, notes{}, api.ToJson)
	require.NoError(t, err)
	require.JSONEq(t, `{"FirstName":"","Tags":null,"Extra":null}`, string(b))
	out, _, _, err := maps.Out[notes](handler, b, api.FromJson)
	require.NoError(t, err)
	require.Nil(t, out.Tags)
	require.Nil(t, out.Extra)
}

func TestIndentMustBeWhitespace(t *testing.T) {
	_, _, _, err := maps.Out[[]byte](
		miruken.BuildUp(newHandler(),
			miruken.Options(stdjson.Options{Indent: "xx"})), notes{}, api.ToJson)
	require.ErrorContains(t, err, "must contain only spaces or tabs")
}

func BenchmarkPolymorphicRoundTrip(b *testing.B) {
	handler := miruken.BuildUp(newHandler(), api.Polymorphic)
	data := TeamData{Id: 9, Name: "Breakaway", Players: []PlayerData{
		{1, "Sean Rose"}, {4, "Mark Kingston"}, {8, "Michael Binder"},
	}}
	js, _, _, err := maps.Out[[]byte](handler, data, api.ToJson)
	require.NoError(b, err)
	b.Run("Marshal", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, _, _, _ = maps.Out[[]byte](handler, data, api.ToJson)
		}
	})
	b.Run("Unmarshal", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, _, _, _ = maps.Out[any](handler, js, api.FromJson)
		}
	})
}
