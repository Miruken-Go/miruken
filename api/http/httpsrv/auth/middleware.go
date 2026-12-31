package auth

import (
	"log"
	"net/http"
	"strings"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/args"
	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/login"
)

type (
	// Scheme binds an http request to a login flow.
	Scheme interface {
		Accept(*http.Request) (miruken.Handler, bool, error)
		Challenge(http.ResponseWriter, *http.Request, error) int
	}

	// Options configures authentication middleware.
	Options struct {
		flows    []flowSpec
		required bool
	}

	// Authentication applies login flows to auth requests.
	Authentication struct {
		options Options
	}

	// FlowBuilder configures a login flow.
	FlowBuilder struct {
		a    *Authentication
		flow flowSpec
	}

	flowSpec struct {
		ref    string
		flow   login.Flow
		scheme Scheme
	}
)

func (b *FlowBuilder) Scheme(scheme Scheme) *Authentication {
	if internal.IsNil(scheme) {
		panic("scheme cannot be nil")
	}
	b.flow.scheme = scheme
	b.a.options.flows = append(b.a.options.flows, b.flow)
	return b.a
}

func (a *Authentication) Constructor(
	_ *struct {
		args.Optional
		args.FromOptions
	}, options Options,
) {
	a.options = options
}

func (a *Authentication) WithFlowAlias(alias string) *FlowBuilder {
	if alias == "" {
		panic("flow alias cannot be empty")
	}
	return &FlowBuilder{a: a, flow: flowSpec{ref: alias}}
}

func (a *Authentication) WithFlow(flow login.Flow) *FlowBuilder {
	if len(flow) == 0 {
		panic("flow cannot be empty")
	}
	return &FlowBuilder{a: a, flow: flowSpec{flow: flow}}
}

func (a *Authentication) Required() *Authentication {
	a.options.required = true
	return a
}

func (a *Authentication) ServeHTTP(
	w http.ResponseWriter,
	r *http.Request,
	h miruken.Handler,
	n func(miruken.Handler),
) {
	for _, flow := range a.options.flows {
		scheme := flow.scheme
		if ch, ok, err := scheme.Accept(r); ok {
			if err != nil {
				log.Printf("auth: %v", err)
				sc := scheme.Challenge(w, r, err)
				w.WriteHeader(sc)
				return
			}
			var ctx *login.Context
			if flow.flow != nil {
				var err error
				if ctx, err = login.NewFlow(flow.flow); err != nil {
					log.Printf("auth: %v", err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
			} else {
				ctx = login.New(flow.ref)
			}
			lh := miruken.AddHandlers(h, ch)
			ps := ctx.Login(lh)
			if sub, err := ps.Await(); err == nil {
				if sub.Authenticated() {
					serveAs(sub, scheme, ctx, lh, h, n)
					return
				}
			} else {
				log.Printf("auth: %v", err)
				statusCode := scheme.Challenge(w, r, err)
				w.WriteHeader(statusCode)
				return
			}
		}
	}

	// Return unauthorized if authentication is required.
	if a.options.required {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	// Provide an unauthenticated subject.
	n(miruken.BuildUp(h, provides.With(security.Snapshot(security.NewSubject()))))
}

// WriteWWWAuthenticateHeader writes the `WWW-Authenticate`
// http response header for the supplied scheme.
// An err is described only as a failed authentication, since what went wrong
// is not for the client.  Supply an "error_description" param to say more.
func WriteWWWAuthenticateHeader(
	w http.ResponseWriter,
	scheme string,
	realm string,
	params map[string]string,
	err error,
) {
	if scheme == "" {
		panic("scheme is required")
	}
	var h strings.Builder
	h.WriteString(scheme)
	write := func(name, value string) {
		if h.Len() > len(scheme) {
			h.WriteString(",")
		}
		h.WriteString(" ")
		h.WriteString(name)
		h.WriteString("=\"")
		h.WriteString(quoted.Replace(value))
		h.WriteString("\"")
	}
	if realm != "" {
		write("realm", realm)
	}
	for k, v := range params {
		write(k, v)
	}
	if _, ok := params["error_description"]; !ok && err != nil {
		write("error_description", "authentication failed")
	}
	w.Header().Add("WWW-Authenticate", h.String())
}

// quoted escapes what would end a quoted string (RFC 9110).
var quoted = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// WithFlowAlias starts a new authentication flow builder
// with an alias to a login flow.
func WithFlowAlias(flow string) *FlowBuilder {
	auth := &Authentication{}
	return auth.WithFlowAlias(flow)
}

// WithFlow starts a new authentication flow builder
// with the definition of a login flow.
func WithFlow(flow login.Flow) *FlowBuilder {
	auth := &Authentication{}
	return auth.WithFlow(flow)
}

// serveAs handles a request as sub, identified by scheme, then ends its login.
func serveAs(
	sub security.Subject,
	scheme any,
	flow *login.Context,
	lh, h miruken.Handler,
	n func(miruken.Handler),
) {
	defer func() {
		if _, err := flow.Logout(lh).Await(); err != nil {
			log.Printf("auth: %v", err)
		}
	}()
	own := security.NewSubject(
		security.WithPrincipals(sub.Principals()...),
		security.WithCredentials(sub.Credentials()...),
		security.WithCredentials(scheme))
	n(miruken.BuildUp(h, provides.With(security.Snapshot(own))))
}
