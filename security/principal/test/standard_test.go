package test

import (
	"reflect"
	"testing"

	"github.com/miruken-go/miruken/v2/security/principal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// named is a principal whose name comes from a struct tag.
type named interface {
	Name() string
	InitWithTag(reflect.StructTag) error
}

func TestNameFromTag(t *testing.T) {
	for kind, p := range map[string]named{
		"id":          new(principal.ID),
		"user":        new(principal.User),
		"email":       new(principal.Email),
		"role":        new(principal.Role),
		"group":       new(principal.Group),
		"entitlement": new(principal.Entitlement),
	} {
		t.Run(kind, func(t *testing.T) {
			require.NoError(t, p.InitWithTag(`name:"admin"`))
			assert.Equal(t, "admin", p.Name())

			require.NoError(t, p.InitWithTag(`other:"x"`))
			assert.Equal(t, "admin", p.Name(), "unchanged without a name")

			assert.Error(t, p.InitWithTag(`name:""`))
		})
	}
}
