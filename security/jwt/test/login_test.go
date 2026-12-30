package test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"maps"
	"math/big"
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
	"github.com/miruken-go/miruken/security/jwt/v2"
	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/login"
	"github.com/miruken-go/miruken/v2/security/login/callback"
	"github.com/miruken-go/miruken/v2/security/principal"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

// login signs the claims with a throwaway key and logs in with the token.
func signIn(t *testing.T, claims gojwt.MapClaims) (security.Subject, error) {
	t.Helper()
	return signInWith(t, claims, nil)
}

// signInWith also adds module options, and leaves out the omitted claims.
func signInWith(
	t *testing.T,
	claims gojwt.MapClaims,
	options map[string]any,
	omit ...string,
) (security.Subject, error) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	claims["iss"], claims["aud"] = "issuer", "audience"
	if _, ok := claims["exp"]; !ok {
		claims["exp"] = time.Now().Add(time.Minute).Unix()
	}
	for _, claim := range omit {
		delete(claims, claim)
	}
	token := gojwt.NewWithClaims(gojwt.SigningMethodRS256, claims)
	token.Header["kid"] = "test"
	signed, err := token.SignedString(key)
	require.NoError(t, err)

	encode := base64.RawURLEncoding.EncodeToString
	moduleOptions := map[string]any{
		"issuer":   "issuer",
		"audience": "audience",
		"jwks": map[string]any{"keys": []any{map[string]any{
			"kty": "RSA", "kid": "test", "alg": "RS256",
			"n": encode(key.N.Bytes()),
			"e": encode(big.NewInt(int64(key.E)).Bytes()),
		}}},
	}
	maps.Copy(moduleOptions, options)
	flow, err := login.NewFlow(login.Flow{{
		Module:  "login.jwt",
		Options: moduleOptions,
	}})
	require.NoError(t, err)

	root, _ := setup.New(jwt.Feature()).Context()
	handler := miruken.AddHandlers(root, callback.NameHandler{Name: signed})
	return flow.Login(handler).Await()
}

func TestLoginAddsThePrincipalsTheTokenNames(t *testing.T) {
	subject, err := signIn(t, gojwt.MapClaims{
		"sub":   "42",
		"email": "a@example.com",
		"scp":   "orders:read orders:write",
		"roles": []any{"admin"},
	})
	require.NoError(t, err)
	require.True(t, principal.All(subject,
		principal.ID("42"),
		principal.Email("a@example.com"),
		jwt.Scope("orders:read"), jwt.Scope("orders:write"),
		principal.Role("admin")), "principals: %v", subject.Principals())
}

func TestLoginAcceptsScopesAsAList(t *testing.T) {
	subject, err := signIn(t, gojwt.MapClaims{"scp": []any{"orders:read"}})
	require.NoError(t, err)
	require.True(t, principal.All(subject, jwt.Scope("orders:read")))
}

func TestLoginRejectsMalformedClaims(t *testing.T) {
	for name, claims := range map[string]gojwt.MapClaims{
		"subject":     {"sub": 42},
		"email":       {"email": 42},
		"scope":       {"scp": 42},
		"scope item":  {"scp": []any{42}},
		"role":        {"roles": 42},
		"group item":  {"groups": []any{42}},
		"entitlement": {"entitlements": map[string]any{}},
	} {
		t.Run(name, func(t *testing.T) {
			var err error
			require.NotPanics(t, func() { _, err = signIn(t, claims) })
			require.ErrorIs(t, err, jwt.ErrInvalidClaims)
		})
	}
}
