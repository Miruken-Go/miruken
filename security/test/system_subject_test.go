package test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken"
	"github.com/miruken-go/miruken/provides"
	"github.com/miruken-go/miruken/security"
	"github.com/miruken-go/miruken/setup"
)

// SystemSubject is a Subject, so it can be supplied wherever one is needed.
func TestSystemSubjectResolvesAsSubject(t *testing.T) {
	ctx, err := setup.New().Context()
	require.NoError(t, err)

	got, _, ok, err := miruken.Resolve[security.Subject](
		miruken.BuildUp(ctx, provides.With(security.SystemSubject)))

	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, security.SystemSubject.Principals(), got.Principals())
}
