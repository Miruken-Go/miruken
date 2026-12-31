package api

import (
	"context"
	"errors"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/either"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/internal/seq"
	"github.com/miruken-go/miruken/v2/promise"
)

type (
	// Routed wraps a message with route information.
	Routed struct {
		Message any
		Route   string
	}

	// Routes is a FilterProvider for routing.
	Routes struct {
		schemes []string
	}

	// RouteReply holds the responses for a route.
	RouteReply struct {
		URI       string
		Responses []any
	}

	PassThroughRouter struct{}

	// routesFilter coordinates miruken.Callback's participating in a batch.
	routesFilter struct{}

	// batchRouter handles Routed batch requests.
	batchRouter struct {
		lock   sync.Mutex // async handlers route at the same time
		groups map[string][]pending
		sent   bool // no more messages are taken
	}

	pending struct {
		message  any
		deferred promise.Deferred[any]
	}
)

var (
	ErrMissingResponse = errors.New("missing batch response")
	ErrBatchCompleted  = errors.New("the batch has already been sent")
)
var ErrMissingScheme = errors.New("the Routes filter requires a non-empty `schemes` tag")

// Routes

func (r *Routes) InitWithTag(tag reflect.StructTag) error {
	if schemes, ok := tag.Lookup("scheme"); ok {
		r.schemes = strings.Split(schemes, ",")
	}
	if len(r.schemes) == 0 {
		return ErrMissingScheme
	}
	return nil
}

func (r *Routes) Required() bool {
	return true
}

func (r *Routes) AppliesTo(
	callback miruken.Callback,
) bool {
	if h, ok := callback.(*handles.It); ok {
		_, ok = h.Source().(Routed)
		return ok
	}
	return false
}

func (r *Routes) Filters(
	_ miruken.Binding,
	_ any,
	_ miruken.Handler,
) ([]miruken.Filter, error) {
	return routesFilterSlice, nil
}

func (r *Routes) Satisfies(routed Routed) bool {
	if u, err := url.Parse(routed.Route); err == nil {
		s := u.Scheme
		if s == "" {
			s = routed.Route
		}
		for _, scheme := range r.schemes {
			if strings.EqualFold(s, scheme) {
				return true
			}
		}
	}
	return false
}

// PassThroughRouter

func (p *PassThroughRouter) Pass(
	_ *struct {
		handles.It
		miruken.SkipFilters
		Routes `scheme:"pass-through"`
	}, routed Routed,
	composer miruken.Handler,
) (any, miruken.HandleResult) {
	r, pr, err := Send[any](composer, routed.Message)
	if err != nil {
		return nil, miruken.NotHandled.WithError(err)
	}
	if pr != nil {
		return pr, miruken.Handled
	}
	return r, miruken.Handled
}

// routesFilter

func (r routesFilter) Order() int {
	return miruken.FilterStageLogging - 1
}

func (r routesFilter) Next(
	_ miruken.Filter,
	next miruken.Next,
	ctx miruken.HandleContext,
	provider miruken.FilterProvider,
) (out []any, po *promise.Promise[[]any], err error) {
	if routes, ok := provider.(*Routes); ok {
		callback := ctx.Callback
		routed := callback.Source().(Routed)
		if routes.Satisfies(routed) {
			composer := ctx.Composer
			if batch := miruken.GetBatch[*batchRouter](composer); batch != nil {
				return next.Handle(
					miruken.Batched[Routed]{Source: routed, Callback: callback},
					ctx.Greedy,
					composer)
			}
		} else {
			return next.Abort()
		}
	}
	return next.Pipe()
}

// batchRouter

func (b *batchRouter) NoConstructor() {}

func (b *batchRouter) Route(
	_ *handles.It, routed Routed,
	ctx miruken.HandleContext,
) *promise.Promise[any] {
	return b.batch(routed, ctx.Greedy)
}

func (b *batchRouter) RouteBatch(
	_ *handles.It, routed miruken.Batched[Routed],
	ctx miruken.HandleContext,
) *promise.Promise[any] {
	return b.batch(routed.Source, ctx.Greedy)
}

func (b *batchRouter) CompleteBatch(
	composer miruken.Handler,
) (any, *promise.Promise[any], error) {
	b.lock.Lock()
	groups := b.groups
	b.groups, b.sent = nil, true
	b.lock.Unlock()

	if len(groups) == 0 {
		return []any{}, nil, nil
	}

	complete := make([]*promise.Promise[any], 0, len(groups))
	for route, group := range groups {
		uri := route
		messages := slices.Collect(
			seq.Map(slices.Values(group), func(p pending) any {
				return p.message
			}))
		routeTo := RouteTo(ConcurrentBatch{messages}, route)
		complete = append(complete,
			promise.Then(sendBatch(composer, routeTo),
				func(results []either.Monad[error, any]) RouteReply {
					responses := make([]any, len(results))
					for i := len(responses); i < len(messages); i++ {
						group[i].deferred.Reject(ErrMissingResponse)
					}
					for i, response := range results {
						responses[i] = either.Fold(response,
							func(err error) any {
								group[i].deferred.Reject(err)
								return err
							},
							func(success any) any {
								group[i].deferred.Resolve(success)
								return success
							})
					}
					return RouteReply{uri, responses}
				}).Catch(func(err error) error {
				canceled := &miruken.CanceledError{Message: "batch canceled", Cause: err}
				for _, p := range group {
					p.deferred.Reject(canceled)
				}
				return err
			}))
	}
	return nil, promise.Coerce[any](promise.All(context.Background(), complete...)), nil
}

func (b *batchRouter) batch(
	routed Routed,
	publish bool,
) *promise.Promise[any] {
	route := routed.Route
	b.lock.Lock()
	defer b.lock.Unlock()
	if b.sent {
		return promise.Reject[any](ErrBatchCompleted)
	}

	var group []pending
	if groups := b.groups; groups != nil {
		group = groups[route]
	} else {
		b.groups = make(map[string][]pending)
	}

	msg := routed.Message
	if publish {
		msg = Published{msg}
	}
	request := pending{
		message:  msg,
		deferred: promise.Defer[any](),
	}
	group = append(group, request)
	b.groups[route] = group

	return request.deferred.Promise()
}

// RouteTo wraps the message in a Routed container.
func RouteTo(message any, route string) Routed {
	if internal.IsNil(message) {
		panic("message cannot be nil")
	}
	if route == "" {
		panic("route cannot be nil or empty")
	}
	return Routed{message, route}
}

var routesFilterSlice = []miruken.Filter{routesFilter{}}
