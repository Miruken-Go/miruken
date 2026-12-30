package principal

import (
	"fmt"
	"slices"

	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/internal/seq"
	"github.com/miruken-go/miruken/v2/security"
)

// StringPrincipal is a generic constraint for string based security.Principal.
type StringPrincipal interface {
	~string
	security.Principal
}

// All returns true if the security.Subject possess all security.Principal's.
func All(subject security.Subject, ps ...security.Principal) bool {
	if internal.IsNil(subject) {
		panic("subject cannot be nil")
	}
	sp := subject.Principals()
	for _, p := range ps {
		if !slices.Contains(sp, p) {
			return false
		}
	}
	return true
}

// Any returns true if the security.Subject possess any security.Principal's.
func Any(subject security.Subject, ps ...security.Principal) bool {
	if internal.IsNil(subject) {
		panic("subject cannot be nil")
	}
	sp := subject.Principals()
	for _, p := range ps {
		if slices.Contains(sp, p) {
			return true
		}
	}
	return false
}

// First returns the first security.Principal of the specified type.
func First[T security.Principal](subject security.Subject) (p T, ok bool) {
	return seq.First(seq.OfType[security.Principal, T](slices.Values(subject.Principals())))
}

// Find returns each security.Principal of the specified type.
func Find[T security.Principal](subject security.Subject) []T {
	return slices.Collect(
		seq.OfType[security.Principal, T](slices.Values(subject.Principals())),
	)
}

// Parse reads a name, or a list of names, as principals of type T.
func Parse[T StringPrincipal](val any) ([]security.Principal, error) {
	switch names := val.(type) {
	case string:
		return []security.Principal{T(names)}, nil
	case []string:
		return slices.Collect(
			seq.Map(slices.Values(names), func(n string) security.Principal {
				return T(n)
			})), nil
	case []any:
		found := make([]security.Principal, len(names))
		for i, n := range names {
			name, ok := n.(string)
			if !ok {
				return nil, fmt.Errorf("principal: name %d is a %T, not a string", i, n)
			}
			found[i] = T(name)
		}
		return found, nil
	default:
		return nil, fmt.Errorf("principal: unrecognized %T value", val)
	}
}
