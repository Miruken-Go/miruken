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

func TestSubjectsWhichCannotChange(t *testing.T) {
	original := security.NewSubject(security.WithPrincipals(principal.Role("x")))
	original.AddCredentials("token")
	for _, subject := range []security.Subject{
		security.SystemSubject, security.Snapshot(original),
	} {
		_, mutable := subject.(security.MutableSubject)
		assert.False(t, mutable, "%T", subject)
	}

	snapshot := security.Snapshot(original)
	original.RemovePrincipals(principal.Role("x"))
	original.RemoveCredentials("token")
	assert.Equal(t, []security.Principal{principal.Role("x")}, snapshot.Principals())
	assert.Equal(t, []any{"token"}, snapshot.Credentials())
	assert.True(t, snapshot.Authenticated())
	assert.Nil(t, security.SystemSubject.Credentials())
}
