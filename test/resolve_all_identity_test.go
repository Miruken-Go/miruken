package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Collecting every answer returns each instance once, while keeping separate
// answers which are merely equal, and lists just as they were provided.

type (
	riNamed interface{ RiName() string }

	riItem struct{ name string }

	riValue string

	// riSelf is an riNamed which also provides one.
	riSelf struct{ riItem }

	// riItself provides itself again.
	riItself struct{ riItem }

	riShared1 struct{}
	riShared2 struct{}
	riEqual1  struct{}
	riEqual2  struct{}
	riList    struct{}

	riAsyncSelf    struct{ riItem }
	riAsyncShared1 struct{}
	riAsyncShared2 struct{}
)

var riShared = &riItem{"shared"}

func (i *riItem) RiName() string { return i.name }
func (v riValue) RiName() string { return string(v) }

func (s *riSelf) Constructor()               { s.name = "self" }
func (*riSelf) Named(_ *provides.It) riNamed { return riValue("other") }

func (s *riItself) Constructor()                 { s.name = "itself" }
func (s *riItself) Again(_ *provides.It) riNamed { return s }

func (*riShared1) Named(_ *provides.It) riNamed { return riShared }
func (*riShared2) Named(_ *provides.It) riNamed { return riShared }
func (*riEqual1) Named(_ *provides.It) riNamed  { return riValue("a") }
func (*riEqual2) Named(_ *provides.It) riNamed  { return riValue("a") }
func (*riList) Named(_ *provides.It) []riNamed  { return []riNamed{riShared, riShared} }

func riLater(value riNamed) *promise.Promise[riNamed] {
	return promise.Then(promise.Resolve(0), func(int) riNamed { return value })
}

func (s *riAsyncSelf) Constructor() { s.name = "self" }
func (s *riAsyncSelf) Again(_ *provides.It) *promise.Promise[riNamed] {
	return riLater(s)
}
func (*riAsyncShared1) Named(_ *provides.It) *promise.Promise[riNamed] {
	return riLater(riShared)
}
func (*riAsyncShared2) Named(_ *provides.It) *promise.Promise[riNamed] {
	return riLater(riShared)
}

func TestResolveAllIdentity(t *testing.T) {
	for name, c := range map[string]struct {
		specs []any
		want  []string
	}{
		"handler with its own provider": {[]any{&riSelf{}}, []string{"self", "other"}},
		"handler providing itself":      {[]any{&riItself{}}, []string{"itself"}},
		"same instance twice":           {[]any{&riShared1{}, &riShared2{}}, []string{"shared"}},
		"equal values":                  {[]any{&riEqual1{}, &riEqual2{}}, []string{"a", "a"}},
		"repeats in a list":             {[]any{&riList{}}, []string{"shared", "shared"}},
		"later, providing itself":       {[]any{&riAsyncSelf{}}, []string{"self"}},
		"later, same instance twice": {
			[]any{&riAsyncShared1{}, &riAsyncShared2{}}, []string{"shared"}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, err := setup.New().Specs(c.specs...).Context()
			require.NoError(t, err)
			all, pa, err := provides.All[riNamed](ctx)
			require.NoError(t, err)
			if pa != nil {
				all, err = pa.Await()
				require.NoError(t, err)
			}
			names := make([]string, len(all))
			for i, n := range all {
				names[i] = n.RiName()
			}
			assert.ElementsMatch(t, c.want, names)
		})
	}
}
