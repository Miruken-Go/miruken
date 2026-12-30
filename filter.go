package miruken

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/promise"
)

// Filter stage priorities.
const (
	FilterStage              = 0
	FilterStageLogging       = 1000
	FilterStageAuthorization = 3000
	FilterStageValidation    = 5000
	FilterStageCreation      = math.MaxInt32
)

type (
	// Next advances to the next step in a pipeline.
	// The optional composer replaces the Handler in the next step.
	// The optional values provide dependencies to the next step.
	Next func(
		composer Handler,
		proceed bool,
		values ...any,
	) ([]any, *promise.Promise[[]any], error)

	// Filter defines a middleware step in a pipeline.
	Filter interface {
		Order() int
		Next(
			// self provided to facilitate late bindings
			self Filter,
			next Next,
			ctx HandleContext,
			provider FilterProvider,
		) ([]any, *promise.Promise[[]any], error)
	}

	// FilterProvider provides one or more Filter's.
	FilterProvider interface {
		Required() bool
		Filters(
			binding Binding,
			callback any,
			composer Handler,
		) ([]Filter, error)
	}

	// FilterAdapter is an adapter for implementing a
	// Filter using late binding method resolution.
	FilterAdapter struct{}

	// FilterInstanceProvider provides existing Filters.
	FilterInstanceProvider struct {
		filters  []Filter
		required bool
	}

	// Filtered is a container of Filters.
	Filtered interface {
		Filters() []FilterProvider
		AddFilters(providers ...FilterProvider)
		RemoveFilters(providers ...FilterProvider)
		RemoveAllFilters()
	}

	// FilterScope implements a container of Filters.
	FilterScope struct {
		providers []FilterProvider
	}
)

// Next

func (n Next) Pipe(values ...any) ([]any, *promise.Promise[[]any], error) {
	return mergeOutput(n(nil, true, values...))
}

func (n Next) PipeAwait(values ...any) []any {
	return mergeOutputAwait(n(nil, true, values...))
}

func (n Next) PipeComposer(
	composer Handler,
	values ...any,
) ([]any, *promise.Promise[[]any], error) {
	return mergeOutput(n(composer, true, values...))
}

func (n Next) PipeComposerAwait(
	composer Handler,
	values ...any,
) []any {
	return mergeOutputAwait(n(composer, true, values...))
}

func (n Next) Handle(
	callback any,
	greedy bool,
	composer Handler,
) ([]any, *promise.Promise[[]any], error) {
	var cb Callback
	if c, ok := callback.(Callback); ok {
		cb = c
	} else {
		var builder HandlesBuilder
		cb = builder.WithCallback(callback).Build()
	}
	if result := composer.Handle(cb, greedy, nil); result.IsError() {
		return nil, nil, result.Error()
	} else if !result.handled {
		return nil, nil, &NotHandledError{callback}
	}
	r, pr := cb.Result(greedy)
	if pr != nil {
		return nil, promise.Slice(pr), nil
	}

	return []any{r}, nil, nil
}

func (n Next) Abort() ([]any, *promise.Promise[[]any], error) {
	return n(nil, false)
}

func (n Next) Fail(err error) ([]any, *promise.Promise[[]any], error) {
	return nil, nil, err
}

// FilterAdapter

func (l FilterAdapter) Next(
	self Filter,
	next Next,
	ctx HandleContext,
	provider FilterProvider,
) ([]any, *promise.Promise[[]any], error) {
	group, err := getFilterBinding(self)
	if err == nil {
		return group.invoke(self, ctx, next, provider)
	}

	return nil, nil, err
}

type (
	// filterSpec describes a Filter.
	filterSpec struct {
		typ      reflect.Type
		required bool
		order    int
	}

	// filterSpecProvider Resolves a Filter specification.
	filterSpecProvider struct {
		spec filterSpec
	}
)

// filterSpecProvider

func (f *filterSpecProvider) Required() bool {
	return f.spec.required
}

func (f *filterSpecProvider) Filters(
	_ Binding,
	_ any,
	composer Handler,
) ([]Filter, error) {
	spec := f.spec
	var builder ProvidesBuilder
	p := builder.WithKey(spec.typ).Build()
	resolve, pr, err := p.Resolve(composer, false)
	if err != nil {
		return nil, err
	}
	if pr != nil {
		resolve, err = pr.Await()
	}
	if resolve != nil && err == nil {
		if filter, ok := resolve.(Filter); ok {
			if spec.order >= 0 {
				if o, ok := filter.(interface{ SetOrder(order int) }); ok {
					o.SetOrder(spec.order)
				}
			}
			return []Filter{filter}, nil
		}
	}
	return nil, err
}

// FilterInstanceProvider

func (f *FilterInstanceProvider) Required() bool {
	return f.required
}

func (f *FilterInstanceProvider) Filters(
	_ Binding,
	_ any,
	_ Handler,
) ([]Filter, error) {
	return f.filters, nil
}

func NewFilterInstanceProvider(
	required bool,
	filters ...Filter,
) *FilterInstanceProvider {
	return &FilterInstanceProvider{filters, required}
}

// FilterScope

func (f *FilterScope) Filters() []FilterProvider {
	return f.providers
}

func (f *FilterScope) AddFilters(providers ...FilterProvider) {
	if len(providers) == 0 {
		return
	}
Loop:
	for _, fp := range providers {
		if fp == nil {
			panic("provider cannot be nil")
		}
		for _, sfp := range f.providers {
			if sfp == fp {
				continue Loop
			}
		}
		f.providers = append(f.providers, fp)
	}
}

func (f *FilterScope) RemoveFilters(providers ...FilterProvider) {
	if len(providers) == 0 {
		return
	}
	for _, fp := range providers {
		if fp == nil {
			panic("provider cannot be nil")
		}
		for i, sfp := range f.providers {
			if sfp == fp {
				f.providers = append(f.providers[:i], f.providers[i+1:]...)
				break
			}
		}
	}
}

func (f *FilterScope) RemoveAllFilters() {
	f.providers = nil
}

// Filter builders

type (
	// FilterOptions are used to control Filter processing.
	FilterOptions struct {
		Providers   []FilterProvider
		SkipFilters Option[bool]
	}
)

// MergeFrom appends the providers from options and keeps the nearest
// SkipFilters setting.  Dispatch merges FilterOptions on every call once
// global filters are installed, so this avoids merging by reflection.
func (f *FilterOptions) MergeFrom(options any) bool {
	var from FilterOptions
	switch o := options.(type) {
	case FilterOptions:
		from = o
	case *FilterOptions:
		if o == nil {
			return false
		}
		from = *o
	default:
		return false
	}
	f.Providers = append(f.Providers, from.Providers...)
	f.SkipFilters.MergeFrom(from.SkipFilters)
	return true
}

var (
	DisableFilters = Options(FilterOptions{SkipFilters: Set(true)})
	EnableFilters  = Options(FilterOptions{SkipFilters: Set(false)})
)

func UseFilters(filters ...Filter) Builder {
	return ProvideFilters(&FilterInstanceProvider{filters, false})
}

func ProvideFilters(providers ...FilterProvider) Builder {
	return Options(FilterOptions{Providers: providers})
}

type (
	// providedFilter models a Filter and its FilterProvider.
	providedFilter struct {
		filter   Filter
		provider FilterProvider
	}
)

// noFilters is the shared empty result of orderFilters.  It must not be nil,
// which callers read as a rejected binding.
var noFilters = make([]providedFilter, 0)

//nolint:cyclop // runs on every dispatch or request; kept whole for speed
func orderFilters(
	options FilterOptions,
	binding Binding,
	callback Callback,
	composer Handler,
	providers ...[]FilterProvider,
) ([]providedFilter, error) {
	skipFilters := options.SkipFilters
	bindingSkip := binding.SkipFilters()
	capacity := 0
	for _, ps := range providers {
		capacity += len(ps)
	}
	if capacity == 0 && options.Providers == nil {
		// Nothing can contribute a filter, so skip the provider
		// bookkeeping and the DisableFilters composer decoration.
		return noFilters, nil
	}
	allProviders := make([]FilterProvider, 0, capacity+len(options.Providers))
	var addProvider = func(p FilterProvider) {
		if p == nil {
			return
		}
		if skipFilters.Set() {
			if skipFilters.Value() && !p.Required() {
				return
			}
		} else if bindingSkip && !p.Required() {
			return
		}
		if ap, ok := p.(interface {
			AppliesTo(Callback) bool
		}); ok {
			if !ap.AppliesTo(callback) {
				return
			}
		}
		allProviders = append(allProviders, p)
	}
	for _, ps := range providers {
		if ps == nil {
			continue
		}
		for _, p := range ps {
			addProvider(p)
		}
	}
	if ps := options.Providers; ps != nil {
		for _, p := range ps {
			addProvider(p)
		}
	}
	if skipFilters != Set(true) {
		composer = BuildUp(composer, DisableFilters)
	}
	allFilters := make([]providedFilter, 0, len(allProviders))
	for _, provider := range allProviders {
		found := false
		filters, err := provider.Filters(binding, callback, composer)
		if filters == nil || err != nil {
			return nil, err
		}
		for _, filter := range filters {
			if filter == nil {
				return nil, nil
			}
			found = true
			allFilters = append(allFilters, providedFilter{
				filter, provider,
			})
		}
		if !found {
			return nil, nil
		}
	}
	if len(allFilters) == 0 {
		return allFilters, nil
	}
	slices.SortFunc(allFilters, func(a, b providedFilter) int {
		fa, fb := a.filter, b.filter
		if fa == fb {
			return 0
		}
		oa, ob := fa.Order(), fb.Order()
		if oa == ob || ob < 0 {
			return -1
		}
		if oa < 0 {
			return 1
		}
		if oa < ob {
			return -1
		}
		return 1
	})
	return allFilters, nil
}

// pipeline carries the mutable state shared by every step of a filter
// chain.  Keeping it in one struct, rather than in variables captured by
// a self-referencing closure, costs two heap allocations per dispatch
// instead of one per captured variable.
type pipeline struct {
	ctx     HandleContext
	filters []providedFilter
	index   int
}

func (p *pipeline) next(
	composer Handler,
	proceed bool,
	values ...any,
) ([]any, *promise.Promise[[]any], error) {
	if !proceed {
		return nil, nil, &RejectedError{p.ctx.Callback}
	}
	if composer != nil {
		p.ctx.Composer = composer
	}
	if len(values) > 0 {
		p.ctx.Composer = BuildUp(p.ctx.Composer, With(values...))
	}
	if p.index < len(p.filters) {
		pf := p.filters[p.index]
		f := pf.filter
		p.index++
		return f.Next(f, p.next, p.ctx, pf.provider)
	}
	return p.ctx.Binding.Invoke(p.ctx)
}

// peekPipeline short-circuits a pipeline whose first filter can answer
// without calling next, which is what a completed Single lifestyle does.
// The first filter is the only one guaranteed to run, so when it returns
// without proceeding every later filter is unreachable and the result is
// exactly what running the pipeline would produce.  Filters ordered before
// it (logging, authorization, validation, ...) make it no longer first, so
// they still run.
func peekPipeline(filters []providedFilter) ([]any, bool) {
	if len(filters) > 0 {
		if p, ok := filters[0].filter.(interface{ peek() ([]any, bool) }); ok {
			return p.peek()
		}
	}
	return nil, false
}

func pipelineInvoke(
	ctx HandleContext,
	filters []providedFilter,
	binding Binding,
) ([]any, *promise.Promise[[]any], error) {
	ctx.Binding = binding
	p := &pipeline{ctx: ctx, filters: filters}
	return p.next(nil, true)
}

type (
	// filterBinding executes a Filter method dynamically.
	filterBinding struct {
		funcCall
		applyTo reflect.Type
		ctxIdx  int
		prvIdx  int
	}

	// filterBindingGroup executes a chain of Filter's dynamically.
	filterBindingGroup []filterBinding

	// compoundHandler uses dynamic Filter's to split callback handling
	// into pure and impure steps for better clarity and testability
	compoundHandler struct {
		handler any
		filters filterBindingGroup
	}
)

func (n *filterBinding) invoke(
	filter any,
	ctx HandleContext,
	next Next,
	provider FilterProvider,
) (out []any, pout *promise.Promise[[]any], err error) {
	var initArgs []any
	if applyTo := n.applyTo; applyTo != nil {
		cb := ctx.Callback
		if src := cb.Source(); src != nil {
			srcTyp := reflect.TypeOf(src)
			switch {
			case srcTyp.AssignableTo(applyTo):
				initArgs = []any{filter, src, next}
			case (srcTyp.Kind() == reflect.Pointer) && srcTyp.Elem().AssignableTo(applyTo):
				initArgs = []any{filter, reflect.ValueOf(src).Elem().Interface(), next}
			default:
				return next(nil, true)
			}
		} else if reflect.TypeOf(cb).AssignableTo(applyTo) {
			initArgs = []any{filter, cb, next}
		} else {
			return next(nil, true)
		}
	} else {
		initArgs = []any{filter, next}
	}
	for i := len(initArgs); i <= len(initArgs)+1; i++ {
		if n.ctxIdx == i {
			initArgs = append(initArgs, ctx)
		} else if n.prvIdx == i {
			initArgs = append(initArgs, provider)
		}
	}
	if out, pout, err = n.Invoke(ctx, initArgs...); err != nil {
		return
	} else if pout == nil {
		pout, _ = out[1].(*promise.Promise[[]any])
		err, _ = out[2].(error)
		out, _ = out[0].([]any)
		return
	}
	pout = promise.Then(pout, func(o []any) []any {
		if err, ok := o[2].(error); ok {
			panic(err)
		} else if ro, ok := o[0].([]any); ok {
			return ro
		}
		return nil
	})
	return
}

func (g filterBindingGroup) invoke(
	filter any,
	ctx HandleContext,
	next Next,
	provider FilterProvider,
) ([]any, *promise.Promise[[]any], error) {
	if len(g) == 1 {
		return g[0].invoke(filter, ctx, next, provider)
	}
	index, length := 0, len(g)
	var n Next
	n = func(
		composer Handler,
		proceed bool,
		values ...any,
	) ([]any, *promise.Promise[[]any], error) {
		if !proceed {
			return nil, nil, &RejectedError{ctx.Callback}
		}
		if composer != nil {
			ctx.Composer = composer
		}
		if index < length {
			fb := g[index]
			index++
			if len(values) > 0 {
				ctx.Composer = BuildUp(ctx.Composer, With(values...))
			}
			return fb.invoke(filter, ctx, n, provider)
		}
		return next(ctx.Composer, true, values...)
	}
	return n(nil, true)
}

func (c compoundHandler) Order() int {
	return math.MaxInt32
}

func (c compoundHandler) Next(
	_ Filter,
	next Next,
	ctx HandleContext,
	provider FilterProvider,
) ([]any, *promise.Promise[[]any], error) {
	if filters := c.filters; filters != nil {
		return filters.invoke(c.handler, ctx, next, provider)
	}
	return next(nil, true)
}

// getFilterBinding discovers a suitable dynamic Filter binding.
// Uses the copy-on-write idiom since reads should be more frequent than writes.
// If ignoreNext is true, the "Next" Filter method will be ignored.
//
//goland:noinspection DuplicatedCode
func getFilterBinding(
	filter Filter,
) (filterBindingGroup, error) {
	typ := reflect.TypeOf(filter)
	if bindings := filterBindingMap.Load(); bindings != nil {
		if group, ok := (*bindings)[typ]; ok {
			return group, nil
		}
	}
	filterBindingLock.Lock()
	defer filterBindingLock.Unlock()
	bindings := filterBindingMap.Load()
	if bindings != nil {
		if group, ok := (*bindings)[typ]; ok {
			return group, nil
		}
		bindings = new(maps.Clone(*bindings))
	} else {
		bindings = &map[reflect.Type]filterBindingGroup{}
	}
	var group filterBindingGroup
	// Methods in Go are sorted in lexicographic order which will
	// determine the order of filter execution.
	for method := range typ.Methods() {
		if method.Name != "Next" {
			if binding, err := parseFilterMethod(&method); err != nil {
				return nil, err
			} else if binding != nil {
				group = append(group, *binding)
			}
		}
	}
	if len(group) > 0 {
		(*bindings)[typ] = group
		filterBindingMap.Store(bindings)
		return group, nil
	}
	return nil, fmt.Errorf(`filter: %v has no compatible dynamic methods`, typ)
}

// parseFilterMethod parses a method to see if it's a suitable dynamic Filter.
// A compatible filter method must have the following signature:
//
//	The first or second argument must be the "Next" filter function.
//	If the second, the first is the callback used to select the filter.
//	The return type must be ([]any, *promise.Promise[[]any], error).
func parseFilterMethod(
	method *reflect.Method,
) (*filterBinding, error) {
	funcType := method.Type
	numArgs := funcType.NumIn()
	if numArgs < 2 || funcType.NumOut() < 3 {
		return nil, nil
	} else if funcType.Out(0) != internal.AnySliceType ||
		funcType.Out(1) != promiseAnySliceType ||
		funcType.Out(2) != internal.ErrorType {
		return nil, nil
	}
	skip := 2    // skip receiver
	nextIdx := 1 // must be 1 or 2
	binding := filterBinding{}
	firstArg := funcType.In(1)
	if firstArg != nextFuncType {
		if numArgs < 3 || funcType.In(2) != nextFuncType {
			return nil, nil
		}
		binding.applyTo = firstArg
		nextIdx = 2
		skip++
	}
	optional, err := binding.optionalArgs(method, nextIdx)
	if err != nil {
		return nil, err
	}
	skip += optional
	args := make([]arg, numArgs-skip)
	if err := buildDependencies(funcType, skip, numArgs, args, 0); err != nil {
		err = fmt.Errorf("filter: %v %q: %w", funcType.In(0), method.Name, err)
		return nil, &MethodBindingError{method, err}
	}
	binding.funcCall = newFuncCall(method.Func, args)
	return &binding, nil
}

// optionalArgs records where the HandleContext and FilterProvider follow
// next, and returns how many of them the method declares.
func (n *filterBinding) optionalArgs(
	method *reflect.Method,
	nextIdx int,
) (found int, err error) {
	funcType := method.Type
	duplicate := func(kind string, first, second int) error {
		return &MethodBindingError{method,
			fmt.Errorf(
				"filter: %v %q has duplicate %s arg at index %v and %v",
				funcType.In(0), method.Name, kind, first, second)}
	}
	for i := nextIdx + 1; i <= nextIdx+2 && i < funcType.NumIn(); i++ {
		switch funcType.In(i) {
		case handleCtxType:
			if n.ctxIdx > 0 {
				return 0, duplicate("HandleContext", n.ctxIdx, i)
			}
			n.ctxIdx = i
			found++
		case filterProviderType:
			if n.prvIdx > 0 {
				return 0, duplicate("FilterProvider", n.prvIdx, i)
			}
			n.prvIdx = i
			found++
		}
	}
	return found, nil
}

var (
	filterBindingLock   sync.Mutex
	nextFuncType        = reflect.TypeFor[Next]()
	filterProviderType  = reflect.TypeFor[FilterProvider]()
	filterBindingMap    = atomic.Pointer[map[reflect.Type]filterBindingGroup]{}
	promiseAnySliceType = reflect.TypeFor[*promise.Promise[[]any]]()
)
