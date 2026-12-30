package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/principal"
	"github.com/stretchr/testify/assert"
)

func TestParse(t *testing.T) {
	two := []security.Principal{principal.Role("a"), principal.Role("b")}
	for _, val := range []any{[]string{"a", "b"}, []any{"a", "b"}} {
		found, err := principal.Parse[principal.Role](val)
		assert.NoError(t, err)
		assert.Equal(t, two, found)
	}

	found, err := principal.Parse[principal.Role]("a")
	assert.NoError(t, err)
	assert.Equal(t, two[:1], found)

	for _, val := range []any{nil, 1, []any{"a", 2}} {
		found, err := principal.Parse[principal.Role](val)
		assert.Error(t, err)
		assert.Nil(t, found)
	}
}
