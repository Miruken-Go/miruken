package test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
)

// Tests for miruken.NoInfer (see docs/design/inference-opt-out.md).
//
// The tests share package level state and must not run in parallel.

type (
	optThing  struct{ from string }
	optWidget struct{ from string }
	optGadget struct{ from string }
	optCmd    struct{ handled bool }

	// optCatchAll provides anything it holds, but opts out of inference.
	optCatchAll struct{ items map[any]any }

	// optSupplier is the only inferable source of optCatchAll.
	optSupplier struct{}

	// The pairs share a key and only the first binding is marked.
	optTypePair   struct{}
	optStringPair struct{}
	optAnyPair    struct{}

	optCmdHandler struct{}

	// optMarkedCtor wrongly marks a constructor.
	optMarkedCtor struct{}
)

var (
	optSupplied      *optCatchAll
	optSupplierCalls int
)

func (c *optCatchAll) NoConstructor() {}

func (c *optCatchAll) Provide(
	_ *struct {
		provides.Strict
		miruken.NoInfer
	}, p *provides.It,
) any {
	return c.items[p.Key()]
}

func (*optSupplier) Supply(_ *provides.It) *optCatchAll {
	optSupplierCalls++
	return optSupplied
}

func (*optTypePair) A(_ *struct {
	provides.It
	miruken.NoInfer
}) *optWidget {
	return &optWidget{"A"}
}

func (*optTypePair) B(_ *provides.It) *optWidget {
	return &optWidget{"B"}
}

func (*optStringPair) A(_ *struct {
	provides.It `key:"gadget"`
	miruken.NoInfer
}) *optGadget {
	return &optGadget{"A"}
}

func (*optStringPair) B(_ *struct {
	provides.It `key:"gadget"`
}) *optGadget {
	return &optGadget{"B"}
}

func (*optAnyPair) A(
	_ *struct {
		provides.Strict
		miruken.NoInfer
	}, _ *provides.It,
) any {
	return nil
}

func (*optAnyPair) B(
	_ *struct{ provides.Strict }, p *provides.It,
) any {
	if p.Key() == reflect.TypeFor[*optThing]() {
		return &optThing{"B"}
	}
	return nil
}

func (*optCmdHandler) Handle(
	_ *struct {
		handles.It
		miruken.NoInfer
	}, c *optCmd,
) {
	c.handled = true
}

func (*optMarkedCtor) Constructor(
	_ *struct {
		provides.It
		miruken.NoInfer
	},
) {
}

func optSetup(t *testing.T, specs ...any) miruken.Handler {
	t.Helper()
	handler, err := setup.New().Specs(specs...).Context()
	require.NoError(t, err)
	return handler
}

func optItems(thing *optThing) *optCatchAll {
	return &optCatchAll{map[any]any{reflect.TypeFor[*optThing](): thing}}
}

func TestNoInferProviderIsNotLookedUp(t *testing.T) {
	optSupplied, optSupplierCalls = optItems(&optThing{"supplied"}), 0
	handler := optSetup(t, &optCatchAll{}, &optSupplier{})

	_, _, ok, err := miruken.Resolve[*optThing](handler)

	require.NoError(t, err)
	require.False(t, ok)
	require.Zero(t, optSupplierCalls)
}

func TestNoInferInstanceInChainStillAnswers(t *testing.T) {
	thing := &optThing{"chain"}
	handler, err := setup.New().
		Specs(&optCatchAll{}).
		Handlers(optItems(thing)).
		Context()
	require.NoError(t, err)

	got, _, ok, err := miruken.Resolve[*optThing](handler)

	require.NoError(t, err)
	require.True(t, ok)
	require.Same(t, thing, got)
}

func TestNoInferDoesNotHideSiblingWithSameType(t *testing.T) {
	handler := optSetup(t, &optTypePair{})

	got, _, ok, err := miruken.Resolve[*optWidget](handler)

	require.NoError(t, err)
	require.True(t, ok)
	// The sibling creates the link, then every binding takes part.
	require.Equal(t, "A", got.from)
}

func TestNoInferDoesNotHideSiblingWithSameStringKey(t *testing.T) {
	handler := optSetup(t, &optStringPair{})

	got, _, ok, err := miruken.ResolveKey[*optGadget](handler, "gadget")

	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "A", got.from)
}

func TestNoInferDoesNotHideSiblingProvidingAny(t *testing.T) {
	handler := optSetup(t, &optAnyPair{})

	got, _, ok, err := miruken.Resolve[*optThing](handler)

	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "B", got.from)
}

func TestNoInferHandlerIsNotInferred(t *testing.T) {
	handler := optSetup(t, &optCmdHandler{})

	cmd := new(optCmd)
	require.False(t, handler.Handle(cmd, false, nil).Handled())
	require.False(t, cmd.handled)

	require.True(t, miruken.AddHandlers(handler, &optCmdHandler{}).
		Handle(cmd, false, nil).Handled())
	require.True(t, cmd.handled)
}

func TestNoInferIsRejectedOutsideMethodBindings(t *testing.T) {
	markedFunc := func(_ *struct {
		provides.It
		miruken.NoInfer
	}) *optThing {
		return &optThing{"func"}
	}
	for name, spec := range map[string]any{
		"constructor": &optMarkedCtor{},
		"function":    markedFunc,
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				err, ok := recover().(error)
				require.True(t, ok, "expected setup to panic with an error")
				_, ok = errors.AsType[*miruken.HandlerRuntimeError](err)
				require.True(t, ok, "expected HandlerRuntimeError, got %v", err)
				require.ErrorContains(t, err, "NoInfer")
			}()
			_, err := setup.New().Specs(spec).Context()
			t.Fatalf("setup did not panic, error: %v", err)
		})
	}
}
