package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

// LateWidget, ShyGadget and SlowGizmo are not ready when first asked for.
type (
	LateWidget struct{ call int }
	ShyGadget  struct{ call int }
	SlowGizmo  struct{ call int }

	LateSingles struct{ widget, gadget, gizmo int }
	LateScoped  struct{ widget, gadget, gizmo int }
)

func (p *LateSingles) Widget(
	_ *struct {
		provides.It
		provides.Single
	},
) *LateWidget {
	p.widget++
	if p.widget == 1 {
		return nil
	}
	return &LateWidget{p.widget}
}

func (p *LateSingles) Gadget(
	_ *struct {
		provides.It
		provides.Single
	},
) (*ShyGadget, miruken.HandleResult) {
	p.gadget++
	if p.gadget == 1 {
		return &ShyGadget{p.gadget}, miruken.NotHandled
	}
	return &ShyGadget{p.gadget}, miruken.Handled
}

func (p *LateSingles) Gizmo(
	_ *struct {
		provides.It
		provides.Single
	},
) *promise.Promise[*SlowGizmo] {
	p.gizmo++
	if p.gizmo == 1 {
		return promise.Resolve[*SlowGizmo](nil)
	}
	return promise.Resolve(&SlowGizmo{p.gizmo})
}

func (p *LateScoped) Widget(
	_ *struct {
		provides.It
		context.Scoped
	},
) *LateWidget {
	p.widget++
	if p.widget == 1 {
		return nil
	}
	return &LateWidget{p.widget}
}

func (p *LateScoped) Gadget(
	_ *struct {
		provides.It
		context.Scoped
	},
) (*ShyGadget, miruken.HandleResult) {
	p.gadget++
	if p.gadget == 1 {
		return &ShyGadget{p.gadget}, miruken.NotHandled
	}
	return &ShyGadget{p.gadget}, miruken.Handled
}

func (p *LateScoped) Gizmo(
	_ *struct {
		provides.It
		context.Scoped
	},
) *promise.Promise[*SlowGizmo] {
	p.gizmo++
	if p.gizmo == 1 {
		return promise.Resolve[*SlowGizmo](nil)
	}
	return promise.Resolve(&SlowGizmo{p.gizmo})
}

func requireRetried[T any](
	t *testing.T,
	handler miruken.Handler,
	call func(T) int,
) {
	t.Helper()
	resolve := func() (T, bool) {
		v, pv, ok, err := provides.Type[T](handler)
		require.NoError(t, err)
		if pv != nil {
			v, err = pv.Await()
			require.NoError(t, err)
		}
		return v, ok
	}
	first, _ := resolve()
	require.Nil(t, first)
	second, ok := resolve()
	require.True(t, ok, "the provider is asked again")
	require.Equal(t, 2, call(second))
	third, _ := resolve()
	require.Equal(t, 2, call(third), "an instance is cached")
}

func TestLifestylesDoNotCacheDeclinedResults(t *testing.T) {
	for name, spec := range map[string]any{
		"Single": &LateSingles{},
		"Scoped": &LateScoped{},
	} {
		setupContext := func(t *testing.T) miruken.Handler {
			t.Helper()
			ctx, err := setup.New().Specs(spec).Context()
			require.NoError(t, err)
			return ctx
		}
		t.Run(name+"/Nil", func(t *testing.T) {
			requireRetried(t, setupContext(t), func(v *LateWidget) int { return v.call })
		})
		t.Run(name+"/NotHandled", func(t *testing.T) {
			requireRetried(t, setupContext(t), func(v *ShyGadget) int { return v.call })
		})
		t.Run(name+"/AsyncNil", func(t *testing.T) {
			requireRetried(t, setupContext(t), func(v *SlowGizmo) int { return v.call })
		})
	}
}
