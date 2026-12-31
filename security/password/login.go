package password

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/creates"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/login/callback"
	"github.com/miruken-go/miruken/v2/security/principal"
)

type (
	// Verifier checks the password for a username.
	Verifier interface {
		VerifyPassword(username string, password []byte) bool
	}

	// Map is a Verifier backed by a map of username and passwords.
	Map map[string][]byte

	// LoginModule authenticates a subject with username and password.
	LoginModule struct {
		verifiers []Verifier
		user      principal.User
		password  *callback.Password
	}
)

var (
	ErrInvalidCredentialsOption = errors.New("invalid credentials option")
	ErrInvalidUsername          = errors.New("invalid username option")
	ErrInvalidPassword          = errors.New("invalid password option")
	ErrMissingUsername          = errors.New("missing username")
	ErrMissingPassword          = errors.New("missing password")
)

// Map

// VerifyPassword takes the same time whether or not the username exists,
// and however much of the password is right.
func (m Map) VerifyPassword(username string, password []byte) bool {
	pwd, ok := m[username]
	// Hashes have one length, which the comparison would otherwise reveal.
	want, got := sha256.Sum256(pwd), sha256.Sum256(password)
	return subtle.ConstantTimeCompare(want[:], got[:]) == 1 && ok
}

// LoginModule

func (l *LoginModule) Constructor(
	_ *struct {
		creates.It `key:"login.pwd"`
	},
	verifiers []Verifier,
) {
	l.verifiers = verifiers
}

func (l *LoginModule) Init(opts map[string]any) error {
	for k, opt := range opts {
		if !strings.EqualFold(k, "credentials") {
			continue
		}
		credentials, err := readCredentials(opt)
		if err != nil {
			return err
		}
		l.verifiers = append(l.verifiers, credentials)
	}
	return nil
}

// readCredentials accepts passwords keyed by username, or a list of
// username and password pairs.
func readCredentials(opt any) (Map, error) {
	switch o := opt.(type) {
	case map[string]any:
		credentials := make(Map, len(o))
		for username, password := range o {
			if err := addCredential(credentials, username, password); err != nil {
				return nil, err
			}
		}
		return credentials, nil
	case []any:
		credentials := make(Map, len(o))
		for _, pair := range o {
			username, password, err := readPair(pair)
			if err != nil {
				return nil, err
			}
			if err := addCredential(credentials, username, password); err != nil {
				return nil, err
			}
		}
		return credentials, nil
	default:
		return nil, ErrInvalidCredentialsOption
	}
}

func readPair(pair any) (username string, password any, err error) {
	credential, ok := pair.(map[string]any)
	if !ok {
		return "", nil, ErrInvalidCredentialsOption
	}
	password = ""
	for k, v := range credential {
		switch strings.ToLower(k) {
		case "username":
			if username, ok = v.(string); !ok {
				return "", nil, ErrInvalidUsername
			}
		case "password":
			if _, ok = v.(string); !ok {
				return "", nil, ErrInvalidPassword
			}
			password = v
		}
	}
	return username, password, nil
}

func addCredential(credentials Map, username string, password any) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return ErrInvalidUsername
	}
	text, ok := password.(string)
	text = strings.TrimSpace(text)
	if !ok || text == "" {
		return ErrInvalidPassword
	}
	credentials[username] = []byte(text)
	return nil
}

func (l *LoginModule) Login(
	subject security.MutableSubject,
	handler miruken.Handler,
) error {
	username := callback.NewName("prompt", "")
	if !handler.Handle(username, false, nil).Handled() {
		return ErrMissingUsername
	}

	password := callback.NewPassword("prompt", false)
	if !handler.Handle(password, false, nil).Handled() {
		return ErrMissingPassword
	}

	user := username.Name()
	for _, verifier := range l.verifiers {
		if !verifier.VerifyPassword(user, password.Password()) {
			continue
		}
		l.user = principal.User(user)
		l.password = password
		subject.AddPrincipals(l.user)
		subject.AddCredentials(l.password)
		break
	}

	return nil
}

func (l *LoginModule) Logout(
	subject security.MutableSubject,
	_ miruken.Handler,
) error {
	// Nothing was added unless the password matched.
	if l.password == nil {
		return nil
	}
	subject.RemovePrincipals(l.user)
	subject.RemoveCredentials(l.password)
	l.password.ClearPassword()
	return nil
}
