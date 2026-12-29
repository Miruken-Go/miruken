package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2/context"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type endedCounter struct{ ended int }

func (c *endedCounter) ContextEnded(*context.Context, any) { c.ended++ }

type changedCounter struct{ changed int }

func (c *changedCounter) ContextChanged(context.Contextual, *context.Context, *context.Context) {
	c.changed++
}

type observedContextual struct{ context.ContextualBase }

func (o *observedContextual) SetContext(ctx *context.Context) { o.ChangeContext(o, ctx) }

func TestDisposedContextObserverIsNotNotified(t *testing.T) {
	ctx := context.New().NewChild()
	removed, kept := &endedCounter{}, &endedCounter{}
	registration := ctx.Observe(removed)
	ctx.Observe(kept)

	registration.Dispose()
	ctx.End(nil)

	assert.Equal(t, 0, removed.ended)
	assert.Equal(t, 1, kept.ended)
}

func TestContextFuncObserverCanBeDisposed(t *testing.T) {
	ctx := context.New().NewChild()
	calls := 0
	registration := ctx.Observe(context.EndedObserverFunc(
		func(*context.Context, any) { calls++ }))

	require.NotPanics(t, registration.Dispose)
	ctx.End(nil)

	assert.Equal(t, 0, calls)
}

func TestDisposedContextualObserverIsNotNotified(t *testing.T) {
	contextual := &observedContextual{}
	removed, kept := &changedCounter{}, &changedCounter{}
	registration := contextual.Observe(removed)
	contextual.Observe(kept)

	registration.Dispose()
	contextual.SetContext(context.New())

	assert.Equal(t, 0, removed.changed)
	assert.Equal(t, 1, kept.changed)
}

func TestContextualFuncObserversCanBeDisposed(t *testing.T) {
	contextual := &observedContextual{}
	var calls []string
	observe := func(name string) context.ChangedObserverFunc {
		return func(context.Contextual, *context.Context, *context.Context) {
			calls = append(calls, name)
		}
	}
	contextual.Observe(observe("first"))
	second := contextual.Observe(observe("second"))

	require.NotPanics(t, second.Dispose)
	contextual.SetContext(context.New())

	assert.Equal(t, []string{"first"}, calls)
}
