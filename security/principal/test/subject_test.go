package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/principal"
	"github.com/stretchr/testify/assert"
)

func TestSubject(t *testing.T) {
	admin, operator := principal.Role("admin"), principal.Role("operator")
	subject := security.NewSubject()
	assert.False(t, subject.Authenticated())

	subject.AddPrincipals(admin, operator, admin)
	subject.AddCredentials("token", "token")
	assert.True(t, subject.Authenticated())
	assert.Len(t, subject.Principals(), 2, "no duplicates")
	assert.Len(t, subject.Credentials(), 1, "no duplicates")

	assert.True(t, principal.All(subject, admin, operator))
	assert.True(t, principal.Any(subject, principal.Role("guest"), admin))
	assert.False(t, principal.Any(subject, principal.Role("guest")))
	assert.False(t, principal.Any(subject), "none asked for")
	assert.Equal(t, []principal.Role{"admin", "operator"},
		principal.Find[principal.Role](subject))
	assert.Empty(t, principal.Find[principal.Group](subject))

	subject.RemovePrincipals(admin)
	subject.RemoveCredentials("token")
	assert.False(t, principal.All(subject, admin))
	assert.Empty(t, subject.Credentials())
}

func TestSystemSubjectCannotChange(t *testing.T) {
	system := security.SystemSubject
	assert.Panics(t, func() { system.AddPrincipals(principal.Role("x")) })
	assert.Panics(t, func() { system.RemovePrincipals(principal.Role("x")) })
	assert.Panics(t, func() { system.AddCredentials("x") })
	assert.Panics(t, func() { system.RemoveCredentials("x") })
	assert.Nil(t, system.Credentials())
}
