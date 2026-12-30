package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A handler with a provider method whose key matches the handler itself is
// still one handler, and is given each callback once.

type (
	spEvent struct{ ran int }

	spNamed interface{ SpName() string }

	spValue string

	// spOpen has an open provider which declines.
	spOpen struct{}

	// spTransient is spOpen made anew for each resolve.
	spTransient struct{ made bool }

	// spNaming is an spNamed which also provides one.
	spNaming struct{}

	// spAsync declines later, and is itself constructed later.
	spAsync struct{}

	spDependency struct{}

	spDependencies struct{}
)

func (*spOpen) On(_ *handles.It, e *spEvent) { e.ran++ }
func (*spOpen) Any(_ *provides.It) any       { return nil }

func (s *spTransient) Constructor(_ *provides.It) {
	s.made = true
}
func (*spTransient) On(_ *handles.It, e *spEvent) { e.ran++ }
func (*spTransient) Any(_ *provides.It) any       { return nil }

func (s spValue) SpName() string { return string(s) }

func (*spNaming) SpName() string               { return "self" }
func (*spNaming) Named(_ *provides.It) spNamed { return spValue("other") }
func (*spNaming) On(_ *handles.It, e *spEvent) { e.ran++ }

func (*spDependencies) New(_ *provides.It) *promise.Promise[*spDependency] {
	return promise.Then(promise.Resolve(0), func(int) *spDependency {
		return &spDependency{}
	})
}

func (*spAsync) Constructor(_ *spDependency)  {}
func (*spAsync) On(_ *handles.It, e *spEvent) { e.ran++ }
func (*spAsync) Any(_ *provides.It) any       { return nil }

func TestProviderOfOwnHandler(t *testing.T) {
	for name, specs := range map[string][]any{
		"open provider":      {&spOpen{}},
		"transient handler":  {&spTransient{}},
		"interface provider": {&spNaming{}},
		"async construction": {&spAsync{}, &spDependencies{}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, err := setup.New().Specs(specs...).Context()
			require.NoError(t, err)

			var published spEvent
			pv, err := miruken.CommandAll(ctx, &published)
			require.NoError(t, err)
			if pv != nil {
				_, err = pv.Await()
				require.NoError(t, err)
			}
			assert.Equal(t, 1, published.ran, "published")

			var sent spEvent
			pv, err = miruken.Command(ctx, &sent)
			require.NoError(t, err)
			if pv != nil {
				_, err = pv.Await()
				require.NoError(t, err)
			}
			assert.Equal(t, 1, sent.ran, "sent")
		})
	}
}
