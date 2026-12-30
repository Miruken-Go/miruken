package authorizes

import (
	"fmt"
	"reflect"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/principal"
)

type (
	// Required is a FilterProvider for authorization.
	Required struct {
		policy any
	}

	// AccessDeniedError indicates authorization failed.
	AccessDeniedError struct {
		Action any
	}

	// filter controls access to actions using policies
	// satisfied by the privileges of a security.Subject.
	filter struct{ miruken.FilterAdapter }
)

// Required

func (r *Required) InitWithTag(tag reflect.StructTag) error {
	if policy, ok := tag.Lookup("policy"); ok {
		r.policy = policy
	}
	return nil
}

func (r *Required) Policy() any {
	return r.policy
}

func (r *Required) Required() bool {
	return true
}

func (r *Required) AppliesTo(
	callback miruken.Callback,
) bool {
	_, ok := callback.(*handles.It)
	return ok
}

func (r *Required) Filters(
	_ miruken.Binding,
	_ any,
	_ miruken.Handler,
) ([]miruken.Filter, error) {
	return filters, nil
}

// AccessDeniedError

func (e *AccessDeniedError) Error() string {
	return fmt.Sprintf("access denied: \"%T\"", e.Action)
}

// filter

func (f filter) Order() int {
	return miruken.FilterStageAuthorization
}

func (f filter) Authorize(
	next miruken.Next,
	ctx miruken.HandleContext,
	provider miruken.FilterProvider,
	subject security.Subject,
) (out []any, pout *promise.Promise[[]any], err error) {
	if ap, ok := provider.(*Required); ok {
		// System skips checks
		if principal.All(subject, security.System) {
			return next.Pipe()
		}
		callback := ctx.Callback
		composer := ctx.Composer
		action := callback.Source()
		// check binding principals
		if !checkBindingPrincipals(ctx.Binding, subject) {
			return nil, nil, &AccessDeniedError{action}
		}
		// perform authorization check; a binding explicitly marked
		// Required must fail closed if no policy handles the check,
		// regardless of the ambient Options.RequirePolicy setting.
		g, pg, err := access(composer, action, true, ap.policy)
		if err != nil {
			// error performing authorization
			return nil, nil, err
		}
		if pg == nil {
			// if denied return AccessDeniedError.
			if !g {
				return nil, nil, &AccessDeniedError{action}
			}
			// perform the next step in the pipeline
			return next.Pipe()
		}
		// asynchronous authorization check
		return nil, promise.Then(pg, func(g bool) []any {
			// if denied return AccessDeniedError.
			if !g {
				panic(&AccessDeniedError{action})
			}
			return next.PipeAwait()
		}), nil
	}
	return next.Abort()
}

func checkBindingPrincipals(
	binding miruken.Binding,
	subject security.Subject,
) bool {
	for _, m := range binding.Metadata() {
		if p, ok := m.(security.Principal); ok {
			if !principal.All(subject, declared(p)) {
				return false
			}
		}
	}
	return true
}

// declared returns p as a subject holds it.  A binding keeps what its handler
// declares by pointer, and a pointer never equals the value it points to.
func declared(p security.Principal) security.Principal {
	if v := reflect.ValueOf(p); v.Kind() == reflect.Pointer && v.Elem().Comparable() {
		if value, ok := v.Elem().Interface().(security.Principal); ok {
			return value
		}
	}
	return p
}

var filters = []miruken.Filter{filter{}}
