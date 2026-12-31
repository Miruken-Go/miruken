package jwt

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/creates"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/login/callback"
	"github.com/miruken-go/miruken/v2/security/principal"
)

type (
	// LoginModule authenticates a subject from a JWT (JSON Web Token).
	// Its options are:
	//
	//	issuer    the required "iss" of a token
	//	audience  the required "aud" of a token
	//	jwks      where the keys come from, as "uri" or "keys"
	//	expiry    "optional" accepts a token without "exp", which never
	//	          expires.  By default a token must have one.
	LoginModule struct {
		noExpiry   bool
		issuer     string
		audience   string
		jwksURI    string
		jwksJSON   json.RawMessage
		token      *jwt.Token
		principals []security.Principal
		jwks       KeySet
	}

	// KeySet provides JWKS (JSON Web Key Sets) to verify JWT signatures.
	KeySet interface {
		At(jwksURI string) *promise.Promise[jwt.Keyfunc]
		From(jwksJSON json.RawMessage) (jwt.Keyfunc, error)
	}

	// Scope is a grouping of claims which effectively represents
	// a permission that is set on a token. e.g. orders:read
	Scope string
)

var (
	ErrScopeNameRequired     = errors.New("scope name is required")
	ErrInvalidIssuerOption   = errors.New("invalid issuer option")
	ErrInvalidAudOption      = errors.New("invalid audience option")
	ErrInvalidExpiryOption   = errors.New(`invalid expiry option, expected "required" or "optional"`)
	ErrIssuerRequired        = errors.New("option issuer is required")
	ErrAudienceRequired      = errors.New("option audience is required")
	ErrInvalidJwksOption     = errors.New("invalid jwks option")
	ErrInvalidJwksURL        = errors.New("invalid jwks.uri option")
	ErrJwksURLOrKeysRequired = errors.New("option jwks.uri or jwks.keys is required")
	ErrMissingToken          = errors.New("missing security token")
	ErrEmptyToken            = errors.New("empty security token")
	ErrInvalidToken          = errors.New("invalid security token")
	ErrInvalidClaims         = errors.New("invalid security claims")
)

//goland:noinspection GoMixedReceiverTypes
func (s Scope) Name() string {
	return string(s)
}

//goland:noinspection GoMixedReceiverTypes
func (s *Scope) InitWithTag(tag reflect.StructTag) error {
	if name, ok := tag.Lookup("name"); ok {
		if name == "" {
			return ErrScopeNameRequired
		}
		*s = Scope(name)
	}
	return nil
}

func (l *LoginModule) Constructor(
	_ *struct {
		creates.It `key:"login.jwt"`
	}, jwks KeySet,
) {
	l.jwks = jwks
}

func (l *LoginModule) Init(opts map[string]any) error {
	for k, opt := range opts {
		var err error
		switch strings.ToLower(k) {
		case "issuer":
			err = readString(opt, &l.issuer, ErrInvalidIssuerOption)
		case "audience":
			err = readString(opt, &l.audience, ErrInvalidAudOption)
		case "jwks":
			err = l.initJwks(opt)
		case "expiry":
			err = l.initExpiry(opt)
		}
		if err != nil {
			return err
		}
	}
	if l.issuer == "" {
		return ErrIssuerRequired
	}
	if l.audience == "" {
		return ErrAudienceRequired
	}
	if (l.jwksURI == "") == (len(l.jwksJSON) == 0) {
		return ErrJwksURLOrKeysRequired
	}
	return nil
}

// initExpiry reads whether a token must expire.
func (l *LoginModule) initExpiry(opt any) error {
	var expiry string
	if err := readString(opt, &expiry, ErrInvalidExpiryOption); err != nil {
		return err
	}
	switch strings.ToLower(expiry) {
	case "required":
		l.noExpiry = false
	case "optional":
		l.noExpiry = true
	default:
		return ErrInvalidExpiryOption
	}
	return nil
}

// initJwks reads where the keys that verify a token come from.
func (l *LoginModule) initJwks(opt any) error {
	jwks, ok := opt.(map[string]any)
	if !ok {
		return ErrInvalidJwksOption
	}
	for k, v := range jwks {
		switch strings.ToLower(k) {
		case "uri":
			if err := readString(v, &l.jwksURI, ErrInvalidJwksURL); err != nil {
				return err
			}
		case "keys":
			js, err := json.Marshal(map[string]any{"keys": v})
			if err != nil {
				return err
			}
			l.jwksJSON = js
		}
	}
	return nil
}

func readString(opt any, into *string, invalid error) error {
	text, ok := opt.(string)
	if !ok {
		return invalid
	}
	*into = text
	return nil
}

func (l *LoginModule) Login(
	subject security.MutableSubject,
	handler miruken.Handler,
) error {
	name := callback.NewName("prompt", "")
	if !handler.Handle(name, false, nil).Handled() {
		return ErrMissingToken
	}
	tokenStr := name.Name()
	if tokenStr == "" {
		return ErrEmptyToken
	}

	keys, err := l.keys()
	if err != nil {
		return err
	}

	checks := []jwt.ParserOption{
		jwt.WithIssuer(l.issuer), jwt.WithAudience(l.audience),
	}
	if !l.noExpiry {
		checks = append(checks, jwt.WithExpirationRequired())
	}
	token, err := jwt.Parse(tokenStr, keys, checks...)
	if err != nil {
		return err
	} else if !token.Valid {
		return ErrInvalidToken
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return ErrInvalidClaims
	}
	// Every claim is read before the subject changes, so a malformed
	// token leaves it untouched.
	principals, err := claimPrincipals(claims)
	if err != nil {
		return err
	}

	l.token = token
	l.principals = append(l.principals, principals...)
	subject.AddPrincipals(principals...)
	subject.AddCredentials(token)
	return nil
}

func (l *LoginModule) Logout(
	subject security.MutableSubject,
	_ miruken.Handler,
) error {
	subject.RemovePrincipals(l.principals...)
	subject.RemoveCredentials(l.token)
	l.token = nil
	return nil
}

func (l *LoginModule) keys() (k jwt.Keyfunc, err error) {
	if ks := l.jwksJSON; len(ks) > 0 {
		k, err = l.jwks.From(ks)
	} else {
		k, err = l.jwks.At(l.jwksURI).Await()
	}
	return
}

// claimPrincipals returns the principals the claims name.
func claimPrincipals(claims jwt.MapClaims) ([]security.Principal, error) {
	var principals []security.Principal

	sub, err := claims.GetSubject()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidClaims, err)
	}
	if sub != "" {
		principals = append(principals, principal.ID(sub))
	}

	for key, val := range claims {
		var found []security.Principal
		ok := true
		switch strings.ToLower(key) {
		case "scp":
			found, ok = scopes(val)
		case "email":
			var email string
			if email, ok = val.(string); ok {
				found = []security.Principal{principal.Email(email)}
			}
		case "role", "roles":
			found, ok = named[principal.Role](val)
		case "group", "groups":
			found, ok = named[principal.Group](val)
		case "entitlement", "entitlements":
			found, ok = named[principal.Entitlement](val)
		}
		if !ok {
			return nil, fmt.Errorf("%w: unrecognized %q claim", ErrInvalidClaims, key)
		}
		principals = append(principals, found...)
	}
	return principals, nil
}

// scopes reads a space separated string of scopes, or a list of them.
func scopes(val any) ([]security.Principal, bool) {
	if text, ok := val.(string); ok {
		fields := strings.Fields(text)
		found := make([]security.Principal, 0, len(fields))
		for _, scope := range fields {
			found = append(found, Scope(scope))
		}
		return found, true
	}
	return named[Scope](val)
}

// named reads a name, or a list of names, as principals of type T.
func named[T principal.StringPrincipal](val any) ([]security.Principal, bool) {
	found, err := principal.Parse[T](val)
	return found, err == nil
}
