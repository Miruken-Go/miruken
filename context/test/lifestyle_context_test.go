package test

import (
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
)

// BindingScoped panics the first time it is bound to a context.
type BindingScoped struct{ context.ContextualBase }

var bindingScopedPanics atomic.Int32

func (s *BindingScoped) Constructor(
	_ *struct {
		provides.It
		context.Scoped
	},
) {
}

func (s *BindingScoped) SetContext(ctx *context.Context) {
	if ctx != nil && bindingScopedPanics.Add(1) == 1 {
		panic("cannot bind")
	}
	s.ChangeContext(s, ctx)
}

// An instance that could not be bound to its context is never handed out.
func TestScopedBindingPanicIsNotProvidedThenRetried(t *testing.T) {
	bindingScopedPanics.Store(0)
	ctx, err := setup.New().Specs(&BindingScoped{}).Context()
	require.NoError(t, err)

	_, _, ok, err := miruken.Resolve[*BindingScoped](ctx)
	require.NoError(t, err)
	require.False(t, ok)

	got, _, ok, err := miruken.Resolve[*BindingScoped](ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.NotNil(t, got.Context())
}
