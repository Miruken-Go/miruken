package test

import (
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
	"github.com/miruken-go/miruken/security/jwt/v2"
	"github.com/stretchr/testify/require"
)

func TestModuleRequiresItsChecks(t *testing.T) {
	keys := map[string]any{"uri": "https://example.com/keys"}
	for name, test := range map[string]struct {
		options map[string]any
		err     error
	}{
		"complete": {map[string]any{
			"issuer": "i", "audience": "a", "jwks": keys}, nil},
		"optional expiry": {map[string]any{
			"issuer": "i", "audience": "a", "jwks": keys, "expiry": "optional"}, nil},
		"no issuer": {map[string]any{
			"audience": "a", "jwks": keys}, jwt.ErrIssuerRequired},
		"no audience": {map[string]any{
			"issuer": "i", "jwks": keys}, jwt.ErrAudienceRequired},
		"unknown expiry": {map[string]any{
			"issuer": "i", "audience": "a", "jwks": keys, "expiry": "never"},
			jwt.ErrInvalidExpiryOption},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, new(jwt.LoginModule).Init(test.options), test.err)
		})
	}
}

func TestLoginRequiresAnExpiry(t *testing.T) {
	_, err := signInWith(t, gojwt.MapClaims{}, nil, "exp")
	require.ErrorIs(t, err, gojwt.ErrTokenRequiredClaimMissing)

	optional := map[string]any{"expiry": "optional"}
	_, err = signInWith(t, gojwt.MapClaims{}, optional, "exp")
	require.NoError(t, err)

	// An expiry which is present is still enforced.
	past := time.Now().Add(-time.Hour).Unix()
	_, err = signInWith(t, gojwt.MapClaims{"exp": past}, optional)
	require.ErrorIs(t, err, gojwt.ErrTokenExpired)
}
