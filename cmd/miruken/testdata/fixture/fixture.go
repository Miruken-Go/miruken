// Package fixture exercises the miruken generator's discovery rules.
package fixture

import (
	"context"
	"strings"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
)

type (
	// Hello is a message; it is the callback source, not a dependency.
	Hello struct{}

	// Clock is a plain dependency of GreeterHandler.
	Clock struct{}

	// Orphan has no signal and nobody depends on it.
	Orphan struct{}

	// Skipped has a signal but opts out.
	//
	//miruken:ignore
	Skipped struct{}

	// Cache has no signal and is only taken by a handler of another package.
	Cache struct{}
)

// GreeterHandler has a callback-spec method (bare policy marker) and
// depends on Clock, a stdlib type and a slice of Cache.
type GreeterHandler struct{}

func (*GreeterHandler) Hello(
	_ *handles.It, _ Hello, _ *Clock, _ *strings.Builder, _ []*Cache,
) {
}

// ClockProvider provides Clock, so Clock registered by reachability
// is provided twice.
type ClockProvider struct{}

func (*ClockProvider) ProvideClock(*provides.It) *Clock { return &Clock{} }

// OpenProvider has a spec struct without a callback; the callback is a
// later argument.
type OpenProvider struct{}

func (*OpenProvider) Build(
	_ *struct{ provides.Single }, _ *provides.It,
) any {
	return nil
}

// Repository is signalled only by its Constructor.
type Repository struct{}

func (*Repository) Constructor() {}

// Starter is signalled by implementing setup.Bootstrap.
type Starter struct{}

var _ setup.Bootstrap = (*Starter)(nil)

func (*Starter) Startup(context.Context, miruken.Handler) *promise.Promise[struct{}] {
	return nil
}

func (*Starter) Shutdown(context.Context) *promise.Promise[struct{}] { return nil }

func (*Skipped) Constructor() {}

// Audit is signalled by implementing miruken.Filter.
type Audit struct{}

func (*Audit) Order() int { return 0 }

func (*Audit) Next(
	miruken.Filter, miruken.Next, miruken.HandleContext, miruken.FilterProvider,
) ([]any, *promise.Promise[[]any], error) {
	return nil, nil, nil
}

// Reporter declares a filter in its spec struct.
type Reporter struct{}

func (*Reporter) Report(
	_ *struct {
		handles.It
		*Audit
	}, _ Hello,
) {
}

// Unmanaged suppresses the implicit provider and has no other signal.
type Unmanaged struct{}

func (*Unmanaged) NoConstructor() {}

// generic types are never registered.
type Box[T any] struct{}

func (*Box[T]) Constructor() {}

// Mailer is a dependency of the Greet function.
type Mailer struct{}

// Greet is a function handler; the function is the registration.
func Greet(_ *handles.It, _ Hello, _ *Mailer) {}

// Stamp is a function provider, so Mailer is provided twice.
func Stamp(*provides.It) *Mailer { return &Mailer{} }

// Quiet opts out.
//
//miruken:ignore
func Quiet(_ *handles.It, _ Hello) {}

func helper(_ *handles.It, _ Hello) {}

// Plain does not start with a callback spec.
func Plain(_ int) {}

// Generic functions cannot be registered without instantiation.
func Generic[T any](_ *handles.It, _ T) {}
