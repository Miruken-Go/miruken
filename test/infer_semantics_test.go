package test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken"
	"github.com/miruken-go/miruken/context"
	"github.com/miruken-go/miruken/handles"
	"github.com/miruken-go/miruken/provides"
	"github.com/miruken-go/miruken/setup"
)

// Characterization tests for inferred dispatch.
//
// These pin the observable behavior of the nested handler lookup performed
// by inference (see docs/design/inference-cache.md, section 2).  They are
// not specifications of ideal behavior: they record what the framework does
// today so that any optimization of the inference path that changes the
// behavior fails here first.  The scenario numbers match the design document.
//
// The tests share a package level counter and must not run in parallel.

type (
	// infCmd collects the ids of the handlers that handled it, in order.
	infCmd struct{ ids []int }

	// infX is a handler with an implicit Single constructor.
	infX struct{ id int }

	// infXProvider provides a new infX on every resolution (transient).
	infXProvider struct{}

	// infS is a handler with no constructor; infSProvider provides it Scoped.
	infS         struct{ id int }
	infSProvider struct{}

	// infDep is a dependency that no registered type provides.
	infDep struct{}

	// infN is a handler whose constructor depends on infDep.
	infN struct{ id int }
)

var infSeq int

func (x *infX) Constructor()                    { infSeq++; x.id = infSeq }
func (x *infX) Handle(_ *handles.It, c *infCmd) { c.ids = append(c.ids, x.id) }

func (*infXProvider) ProvideX(_ *provides.It) *infX {
	infSeq++
	return &infX{id: infSeq}
}

func (s *infS) NoConstructor()                  {}
func (s *infS) Handle(_ *handles.It, c *infCmd) { c.ids = append(c.ids, s.id) }

func (*infSProvider) ProvideS(
	_ *struct{ context.Scoped }, _ *provides.It,
) *infS {
	infSeq++
	return &infS{id: infSeq}
}

func (n *infN) Constructor(_ *infDep)           { infSeq++; n.id = infSeq }
func (n *infN) Handle(_ *handles.It, c *infCmd) { c.ids = append(c.ids, n.id) }

// infRun dispatches a new command and returns the handler ids and result.
func infRun(h miruken.Handler, greedy bool) ([]int, miruken.HandleResult) {
	c := new(infCmd)
	r := h.Handle(c, greedy, nil)
	return c.ids, r
}

func infIds(t *testing.T, h miruken.Handler, greedy bool) []int {
	t.Helper()
	ids, r := infRun(h, greedy)
	require.False(t, r.IsError())
	return ids
}

// S1: a Single handler is constructed once and reused.
func TestInferSingleIsReused(t *testing.T) {
	infSeq = 0
	h, _ := setup.New().Specs(&infX{}).Context()
	require.Equal(t, []int{1}, infIds(t, h, false))
	require.Equal(t, []int{1}, infIds(t, h, false))
	require.Equal(t, []int{1}, infIds(t, h, false))
	require.Equal(t, []int{1}, infIds(t, h, true))
}

// S2: values stored in a context never take part in inference because
// NewProvider only answers *Provides and inference resolves with *Resolves.
func TestInferIgnoresStoredValues(t *testing.T) {
	infSeq = 0
	ctx, _ := setup.New().Specs(&infX{}).Context()
	require.Equal(t, []int{1}, infIds(t, ctx, false))
	ctx.Store(&infX{id: 100})
	require.Equal(t, []int{1}, infIds(t, ctx, false))
	require.Equal(t, []int{1}, infIds(t, ctx, true))
}

// S3: the same holds for a child context.
func TestInferIgnoresChildStoredValues(t *testing.T) {
	infSeq = 0
	ctx, _ := setup.New().Specs(&infX{}).Context()
	child := ctx.NewChild()
	child.Store(&infX{id: 200})
	require.Equal(t, []int{1}, infIds(t, child, false))
	require.Equal(t, []int{1}, infIds(t, child, true))
	require.Equal(t, []int{1}, infIds(t, ctx, true))
}

// S4: an explicit instance handles first; greedy dispatch then also reaches
// the inferred Single instance.
func TestInferWithExplicitInstance(t *testing.T) {
	infSeq = 0
	h, _ := setup.New().
		Specs(&infX{}).
		Handlers(&infX{id: 300}).
		Context()
	require.Equal(t, []int{300}, infIds(t, h, false))
	require.Equal(t, []int{300, 1}, infIds(t, h, true))
}

// S5: a Scoped provider yields one instance per context where the call began.
func TestInferScopedIsPerContext(t *testing.T) {
	infSeq = 0
	ctx, _ := setup.New().Specs(&infS{}, &infSProvider{}).Context()
	c1, c2 := ctx.NewChild(), ctx.NewChild()
	require.Equal(t, []int{1}, infIds(t, ctx, false))
	require.Equal(t, []int{2}, infIds(t, c1, false))
	require.Equal(t, []int{2}, infIds(t, c1, false))
	require.Equal(t, []int{3}, infIds(t, c2, false))
}

// S6: a transient provider runs on every resolution, even when a non-greedy
// dispatch does not use its result.  The first success handles the command,
// but each lookup still constructs a new transient instance (ids 3 and 4 are
// consumed by the unused lookups; id 2 is the Single constructor).
func TestInferTransientProviderRunsEveryCall(t *testing.T) {
	infSeq = 0
	h, _ := setup.New().Specs(&infXProvider{}, &infX{}).Context()
	require.Equal(t, []int{1}, infIds(t, h, false))
	require.Equal(t, []int{3}, infIds(t, h, false))
	require.Equal(t, []int{4}, infIds(t, h, false))
	require.Equal(t, []int{5, 2}, infIds(t, h, true))
	require.Equal(t, []int{6, 2}, infIds(t, h, true))
}

// R7: a provider that cannot be constructed now (unsatisfied dependency) is
// attempted again later; the absence is not remembered.  Storing the
// dependency in the context satisfies the next resolution.
func TestInferNegativeResultIsNotRemembered(t *testing.T) {
	infSeq = 0
	ctx, _ := setup.New().Specs(&infN{}).Context()
	ids, r := infRun(ctx, false)
	require.False(t, r.IsError())
	require.False(t, r.Handled())
	require.Empty(t, ids)

	ctx.Store(&infDep{})
	require.Equal(t, []int{1}, infIds(t, ctx, false))
	require.Equal(t, []int{1}, infIds(t, ctx, false))
}

// A dependency stored in one child context satisfies a constructor only for
// lookups that begin in that child; the Single is then shared by everyone.
func TestInferNegativeResultIsPerChain(t *testing.T) {
	infSeq = 0
	ctx, _ := setup.New().Specs(&infN{}).Context()
	withDep, without := ctx.NewChild(), ctx.NewChild()
	withDep.Store(&infDep{})

	_, r := infRun(without, false)
	require.False(t, r.Handled())

	require.Equal(t, []int{1}, infIds(t, withDep, false))

	// once constructed the Single is visible from every chain
	require.Equal(t, []int{1}, infIds(t, without, false))
}
