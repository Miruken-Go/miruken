package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/args"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

type (
	Greeting struct{ Word string }
	Greet    struct{}
	greeter  struct{}
)

func (greeter) Greet(
	_ *handles.It, _ Greet,
	_ *struct{ args.FromOptions }, greeting *Greeting,
) string {
	return greeting.Word
}

func TestOptionsInjectedByPointer(t *testing.T) {
	ctx, err := setup.New().Specs(&greeter{}).Context()
	require.NoError(t, err)

	word, _, err := miruken.Execute[string](
		miruken.BuildUp(ctx, miruken.Options(Greeting{"hello"})), Greet{})
	require.NoError(t, err)
	require.Equal(t, "hello", word)

	_, _, err = miruken.Execute[string](ctx, Greet{})
	require.Error(t, err, "the options are required")
}

func TestOptionSetValue(t *testing.T) {
	var option miruken.Option[int]
	option.SetValue(5)
	require.True(t, option.Set())
	require.Equal(t, 5, option.ValueOrDefault(1))
}
