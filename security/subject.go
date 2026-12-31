package security

import (
	"slices"

	"github.com/miruken-go/miruken/v2/internal/seq"
)

type (
	// Principal identifies a Subject.
	Principal interface {
		Name() string
	}

	// Subject is any entity that requests access to a resource.
	// e.g. Process, Machine, Service or User
	Subject interface {
		// Authenticated returns true if this Subject is authenticated.
		Authenticated() bool

		// Principals return the identities of this Subject.
		// e.g. UserId, Username, Group or Role
		Principals() []Principal

		// Credentials return security attributes of this Subject.
		// e.g. passwords, certificates, claims
		Credentials() []any
	}

	// MutableSubject is a Subject being authenticated.  Only the login process
	// changes a subject; everything else is given a Subject.
	MutableSubject interface {
		Subject

		// AddPrincipals adds any new principals to this Subject.
		AddPrincipals(ps ...Principal)

		// AddCredentials add any new credentials to this Subject.
		AddCredentials(cs ...any)

		// RemovePrincipals remove the principals from this Subject.
		RemovePrincipals(ps ...Principal)

		// RemoveCredentials remove the credentials from this Subject.
		RemoveCredentials(cs ...any)
	}

	// SubjectOption allows configuration of new Subject.
	SubjectOption func(subject MutableSubject)

	mutableSubject struct {
		principals  []Principal
		credentials []any
	}

	system struct{}

	systemSubject struct {
		principals []Principal
	}
)

// mutableSubject

func (s *mutableSubject) Authenticated() bool {
	return len(s.principals) > 0 || len(s.credentials) > 0
}

func (s *mutableSubject) Principals() []Principal {
	return s.principals
}

func (s *mutableSubject) Credentials() []any {
	return s.credentials
}

func (s *mutableSubject) AddPrincipals(ps ...Principal) {
	for _, p := range ps {
		if !slices.Contains(s.principals, p) {
			s.principals = append(s.principals, p)
		}
	}
}

func (s *mutableSubject) RemovePrincipals(ps ...Principal) {
	s.principals = slices.Collect(seq.Except(slices.Values(s.principals), slices.Values(ps)))
}

func (s *mutableSubject) AddCredentials(cs ...any) {
	for _, c := range cs {
		if !slices.Contains(s.credentials, c) {
			s.credentials = append(s.credentials, c)
		}
	}
}

func (s *mutableSubject) RemoveCredentials(cs ...any) {
	s.credentials = slices.Collect(seq.Except(slices.Values(s.credentials), slices.Values(cs)))
}

// system

func (s system) Name() string {
	return "system"
}

// systemSubject

func (s systemSubject) Authenticated() bool {
	return false
}

func (s systemSubject) Principals() []Principal {
	return s.principals
}

func (s systemSubject) Credentials() []any {
	return nil
}

// WithPrincipals configures a Subject with initial principals.
func WithPrincipals(ps ...Principal) SubjectOption {
	return func(sub MutableSubject) {
		sub.AddPrincipals(ps...)
	}
}

// WithCredentials configures a Subject with initial credentials.
func WithCredentials(cs ...any) SubjectOption {
	return func(sub MutableSubject) {
		sub.AddCredentials(cs...)
	}
}

// NewSubject creates a new Subject with optional principals and credentials.
func NewSubject(opts ...SubjectOption) MutableSubject {
	sub := &mutableSubject{}
	for _, opt := range opts {
		if opt != nil {
			opt(sub)
		}
	}
	return sub
}

var (
	// System defines a singleton principal that can be used
	// to bypass security checks.
	// e.g. internal service to service interactions
	System = system{}

	// SystemSubject is a singleton Subject used to bypass security.
	SystemSubject = systemSubject{[]Principal{System}}
)

var _ Subject = systemSubject{}

// snapshot is a Subject which cannot be changed.
type snapshot struct {
	principals  []Principal
	credentials []any
}

func (s snapshot) Authenticated() bool {
	return len(s.principals) > 0 || len(s.credentials) > 0
}

func (s snapshot) Principals() []Principal {
	return slices.Clip(s.principals)
}

func (s snapshot) Credentials() []any {
	return slices.Clip(s.credentials)
}

// Snapshot returns a copy of subject which cannot be changed, and does not
// change when subject does.
func Snapshot(subject Subject) Subject {
	return snapshot{
		principals:  slices.Clone(subject.Principals()),
		credentials: slices.Clone(subject.Credentials()),
	}
}
