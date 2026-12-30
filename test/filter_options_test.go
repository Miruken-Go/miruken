package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests pin how FilterOptions from a handler chain are combined.

type namedProvider struct{ name string }

func (namedProvider) Required() bool { return false }

func (namedProvider) Filters(
	miruken.Binding, any, miruken.Handler,
) ([]miruken.Filter, error) {
	return nil, nil
}

func TestFilterOptionsMerge(t *testing.T) {
	a, b, c := namedProvider{"a"}, namedProvider{"b"}, namedProvider{"c"}
	get := func(t *testing.T, builders ...miruken.Builder) miruken.FilterOptions {
		t.Helper()
		root, err := setup.New().Context()
		require.NoError(t, err)
		handler := miruken.BuildUp(root, builders...)
		options, ok := miruken.GetOptions[miruken.FilterOptions](handler)
		require.True(t, ok)
		return options
	}

	t.Run("providers are appended, nearest first", func(t *testing.T) {
		options := get(t,
			miruken.ProvideFilters(a),
			miruken.ProvideFilters(b, c))
		assert.Equal(t, []miruken.FilterProvider{b, c, a}, options.Providers)
	})

	t.Run("the nearest skip setting wins", func(t *testing.T) {
		options := get(t, miruken.EnableFilters, miruken.DisableFilters)
		assert.True(t, options.SkipFilters.Set())
		assert.True(t, options.SkipFilters.Value())

		options = get(t, miruken.DisableFilters, miruken.EnableFilters)
		assert.True(t, options.SkipFilters.Set())
		assert.False(t, options.SkipFilters.Value())
	})

	t.Run("an unset skip setting does not hide one behind it", func(t *testing.T) {
		options := get(t, miruken.DisableFilters, miruken.ProvideFilters(a))
		assert.True(t, options.SkipFilters.Value())
		assert.Equal(t, []miruken.FilterProvider{a}, options.Providers)
	})

	t.Run("options given by pointer", func(t *testing.T) {
		options := get(t, miruken.Options(&miruken.FilterOptions{
			Providers: []miruken.FilterProvider{a},
		}))
		assert.Equal(t, []miruken.FilterProvider{a}, options.Providers)
	})

	t.Run("the source options are not changed", func(t *testing.T) {
		source := &miruken.FilterOptions{
			Providers: make([]miruken.FilterProvider, 1, 4),
		}
		source.Providers[0] = a
		options := get(t,
			miruken.ProvideFilters(b),
			miruken.Options(source))
		options.Providers[0] = c
		assert.Equal(t, []miruken.FilterProvider{a}, source.Providers)
	})
}

// Inside a handler, options are asked for through a CompositionScope.
func TestFilterOptionsThroughComposition(t *testing.T) {
	a, b := namedProvider{"a"}, namedProvider{"b"}
	root, err := setup.New().Context()
	require.NoError(t, err)

	composed := func(handler miruken.Handler) miruken.Handler {
		return &miruken.CompositionScope{Handler: handler}
	}

	options, ok := miruken.GetOptions[miruken.FilterOptions](
		composed(miruken.BuildUp(root, miruken.ProvideFilters(a))))
	assert.True(t, ok)
	assert.Equal(t, []miruken.FilterProvider{a}, options.Providers)

	options, ok = miruken.GetOptions[miruken.FilterOptions](composed(root))
	assert.False(t, ok, "nothing answers")
	assert.Empty(t, options.Providers)

	existing := miruken.FilterOptions{Providers: []miruken.FilterProvider{b}}
	assert.True(t, miruken.GetOptionsInto(
		composed(miruken.BuildUp(root, miruken.ProvideFilters(a))), &existing))
	assert.Equal(t, []miruken.FilterProvider{b, a}, existing.Providers)

	var created *miruken.FilterOptions
	assert.True(t, miruken.GetOptionsInto(
		composed(miruken.BuildUp(root, miruken.ProvideFilters(a))), &created))
	require.NotNil(t, created)
	assert.Equal(t, []miruken.FilterProvider{a}, created.Providers)
}

func TestSetupFilterOrder(t *testing.T) {
	a, b, c, d, e := namedProvider{"a"}, namedProvider{"b"},
		namedProvider{"c"}, namedProvider{"d"}, namedProvider{"e"}
	builder := setup.New().
		Filters(a).
		Filters(b, c).
		Builders(miruken.ProvideFilters(d))
	builder.Filters(e)
	root, err := builder.Context()
	require.NoError(t, err)

	options, ok := miruken.GetOptions[miruken.FilterOptions](root)
	require.True(t, ok)
	assert.Equal(t,
		[]miruken.FilterProvider{e, d, b, c, a}, options.Providers)
}
