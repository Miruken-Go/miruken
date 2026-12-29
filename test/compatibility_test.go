package test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
)

// Behaviors applications rely on that an optimization once changed.

type (
	compatCmd struct{ handled bool }

	compatHandler struct{}

	// compatGuarded refuses every dispatch with a CallbackGuard.
	compatGuarded struct{ consulted bool }

	compatGuardedHandler struct{}

	compatDep struct{}

	compatDepProvider struct{}

	// compatProvider embeds a built-in provider but resolves a
	// dependency while providing its filters.
	compatProvider struct {
		miruken.FilterInstanceProvider
		skipFilters []bool
	}

	compatFilter struct{ calls int }

	// compatGrab keeps the composer it was handled with.
	compatGrab struct{ composer miruken.Handler }

	compatGrabHandler struct{}
)

func (*compatHandler) Handle(_ *handles.It, cmd *compatCmd) {
	cmd.handled = true
}

func (c *compatGuarded) CanDispatch(any, miruken.Binding) (func(), bool) {
	c.consulted = true
	return nil, false
}

func (*compatGuardedHandler) Handle(_ *handles.It, _ *compatGuarded) {}

func (*compatDepProvider) Provide(_ *provides.It) *compatDep {
	return &compatDep{}
}

func (p *compatProvider) Required() bool { return false }

func (p *compatProvider) Filters(
	_ miruken.Binding, _ any, composer miruken.Handler,
) ([]miruken.Filter, error) {
	options, _ := miruken.GetOptions[miruken.FilterOptions](composer)
	p.skipFilters = append(p.skipFilters, options.SkipFilters == miruken.Set(true))
	return []miruken.Filter{&compatFilter{}}, nil
}

func (f *compatFilter) Order() int { return miruken.FilterStage }

func (f *compatFilter) Next(
	_ miruken.Filter,
	next miruken.Next,
	_ miruken.HandleContext, //nolint:gocritic // signature of miruken.Filter
	_ miruken.FilterProvider,
) ([]any, *promise.Promise[[]any], error) {
	f.calls++
	return next.Pipe()
}

func (*compatGrabHandler) Handle(
	_ *handles.It, grab *compatGrab, composer miruken.Handler,
) {
	grab.composer = composer
}

func compatSetup(t *testing.T, specs ...any) *context.Context {
	t.Helper()
	ctx, err := setup.New().Specs(specs...).Context()
	require.NoError(t, err)
	return ctx
}

func TestCallbackGuardIsConsulted(t *testing.T) {
	handler := compatSetup(t, &compatGuardedHandler{})
	guarded := &compatGuarded{}

	_, err := miruken.Command(handler, guarded)

	require.Error(t, err)
	require.True(t, guarded.consulted)
}

func TestEmbeddedProviderSeesDisabledFilters(t *testing.T) {
	provider := &compatProvider{}
	handler := miruken.BuildUp(
		compatSetup(t, &compatHandler{}, &compatDepProvider{}),
		miruken.ProvideFilters(provider))

	_, err := miruken.Command(handler, &compatCmd{})

	require.NoError(t, err)
	require.NotEmpty(t, provider.skipFilters)
	for _, skipped := range provider.skipFilters {
		require.True(t, skipped)
	}
}

func TestCapturedComposerSeesFiltersAddedLater(t *testing.T) {
	ctx := context.New(compatSetup(t, &compatHandler{}, &compatGrabHandler{}))
	grab := &compatGrab{}
	_, err := miruken.Command(ctx, grab)
	require.NoError(t, err)
	_, err = miruken.Command(grab.composer, &compatCmd{})
	require.NoError(t, err)

	filter := &compatFilter{}
	ctx.AppendHandlers(miruken.BuildUp(
		miruken.AddHandlers(&miruken.MutableHandlers{}),
		miruken.ProvideFilters(miruken.NewFilterInstanceProvider(false, filter))))
	_, err = miruken.Command(grab.composer, &compatCmd{})

	require.NoError(t, err)
	require.Positive(t, filter.calls)
}
