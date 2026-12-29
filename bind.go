package miruken

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/promise"
)

type (
	// Binding connects a Callback to a handler.
	Binding interface {
		Filtered
		Key() any
		Strict() bool
		SkipFilters() bool
		Async() bool
		Exported() bool
		Metadata() []any
		LogicalOutputType() reflect.Type
		Invoke(
			ctx HandleContext,
			initArgs ...any,
		) ([]any, *promise.Promise[[]any], error)
	}

	// BindingBase implements common binding contract.
	BindingBase struct {
		FilterScope
		flags    bindingFlags
		metadata []any
	}

	// BindingReducer aggregates Binding results.
	BindingReducer func(
		binding Binding,
		result HandleResult,
	) (HandleResult, bool)

	// BindingParser is an extension for binding customizations.
	BindingParser interface {
		parse(
			index int,
			field *reflect.StructField,
			binding any,
			tags ...reflect.StructTag,
		) (bound bool, err error)
	}

	// BindingParserFunc implements a BindingParser using a function.
	BindingParserFunc func(
		index int,
		field *reflect.StructField,
		binding any,
		tags ...reflect.StructTag,
	) (bound bool, err error)

	// Strict Binding's do not expand results.
	Strict struct{}

	// Optional marks a dependency not required.
	Optional struct{}

	// SkipFilters skips all non-required filters.
	SkipFilters struct{}

	// NoInfer marks a method binding that does not, by itself,
	// cause its handler to be inferred.  If another binding
	// of the handler creates the inference link for the same
	// key, the handler is inferred and every matching binding
	// takes part.  Instances already in the handler chain are
	// unaffected.  It is rejected on constructors and functions.
	NoInfer struct{}

	// BindingGroup marks bindings that aggregate
	// one or more binding metadata.
	BindingGroup struct{}
)

// BindingParserFunc

func (b BindingParserFunc) parse(
	index int,
	field *reflect.StructField,
	binding any,
	tags ...reflect.StructTag,
) (bound bool, err error) {
	return b(index, field, binding, tags...)
}

// BindingGroup

func (BindingGroup) DefinesBindingGroup() {}

// BindingBase

func (b *BindingBase) Strict() bool {
	return b.flags&bindingStrict == bindingStrict
}

func (b *BindingBase) SkipFilters() bool {
	return b.flags&bindingSkipFilters == bindingSkipFilters
}

func (b *BindingBase) NoInfer() bool {
	return b.flags&bindingNoInfer == bindingNoInfer
}

func (b *BindingBase) Async() bool {
	return b.flags&bindingAsync == bindingAsync
}

func (b *BindingBase) Metadata() []any {
	return b.metadata
}

type (
	// bindingSpec captures a Binding specification.
	bindingFlags uint8

	bindingSpec struct {
		policies    []policyKey
		flags       bindingFlags
		filters     []FilterProvider
		constraints []Constraint
		metadata    []any
		arg         arg
		lt          reflect.Type
	}

	// bindingSpecFactory creates bindingSpec's from type metadata.
	bindingSpecFactory struct {
		cache   map[reflect.Type]Policy
		parsers []BindingParser
	}

	// policyKey binds a Policy to a key for lookup.
	policyKey struct {
		policy Policy
		key    any
	}
)

const (
	bindingStrict = bindingFlags(1 << iota)
	bindingOptional
	bindingSkipFilters
	bindingAsync
	bindingNoInfer
	bindingNone = bindingFlags(0)
)

// bindingSpec

func (b *bindingSpec) addPolicy(
	policy Policy,
	field *reflect.StructField,
) error {
	pk := policyKey{policy: policy}
	if key, ok := field.Tag.Lookup("key"); ok {
		for _, pk := range b.policies {
			if pk.policy == policy && pk.key == key {
				return fmt.Errorf("duplicate key \"%s\"", key)
			}
		}
		pk.key = key
	}
	b.policies = append(b.policies, pk)
	return nil
}

func (b *bindingSpec) addFilterProvider(
	provider FilterProvider,
) error {
	b.filters = append(b.filters, provider)
	// Add any constraints required by the provider.
	if constraints, ok := provider.(ConstraintSource); ok {
		for _, constraint := range constraints.Constraints() {
			if err := b.addConstraint(constraint); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *bindingSpec) addConstraint(
	constraint Constraint,
) error {
	for _, c := range b.constraints {
		if merge, ok := c.(interface {
			Merge(Constraint) bool
		}); ok && merge.Merge(constraint) {
			return nil
		}
	}
	b.constraints = append(b.constraints, constraint)
	return nil
}

func (b *bindingSpec) setStrict(
	_ int,
	_ *reflect.StructField,
	_ bool,
) error {
	b.flags |= bindingStrict
	return nil
}

func (b *bindingSpec) setSkipFilters(
	_ int,
	_ *reflect.StructField,
	_ bool,
) error {
	b.flags |= bindingSkipFilters
	return nil
}

func (b *bindingSpec) setNoInfer() {
	b.flags |= bindingNoInfer
}

// rejectNoInfer fails bindings that cannot honor NoInfer,
// since ignoring it would hide a mistake.
func (b *bindingSpec) rejectNoInfer(kind string) error {
	if b.flags&bindingNoInfer == bindingNoInfer {
		return fmt.Errorf("NoInfer applies only to method bindings, not a %s", kind)
	}
	return nil
}

func (b *bindingSpec) addMetadata(
	metadata any,
) error {
	b.metadata = append(b.metadata, metadata)
	return nil
}

func (b *bindingSpec) bindingBase() BindingBase {
	return BindingBase{
		FilterScope{b.filters},
		b.flags, b.metadata,
	}
}

func (b *bindingSpec) setLogicalOutputType(lt reflect.Type) {
	switch lt {
	case internal.ErrorType, handleResType:
		break
	default:
		b.lt = lt
	}
}

func (b *bindingSpec) complete() error {
	provider := ConstraintProvider{b.constraints}
	b.filters = append(b.filters, &provider)
	return nil
}

// bindingSpecFactory

func (p *bindingSpecFactory) createSpec(
	typ reflect.Type,
	minArgs int,
) (spec *bindingSpec, err error) {
	if typ.Kind() != reflect.Func || typ.NumIn() < minArgs {
		return nil, nil
	}
	specType := typ.In(minArgs - 1)
	// Is it a policy spec?
	if spec, err = p.structSpec(specType); err != nil {
		return nil, err
	}
	if spec != nil && len(spec.policies) > 0 {
		return spec, nil
	}
	// Is it a Callback arg?
	if spec == nil && specType.Kind() != reflect.Interface && specType.Implements(callbackType) {
		spec = &bindingSpec{
			arg:      CallbackArg{},
			policies: []policyKey{{policy: p.policyOf(specType)}},
			filters:  []FilterProvider{&ConstraintProvider{}},
		}
	}
	if spec == nil {
		return nil, nil
	}
	p.addCallbackPolicies(spec, typ, minArgs)
	if len(spec.policies) == 0 {
		return nil, nil
	}
	return spec, nil
}

// structSpec parses a pointer to an anonymous struct or binding group,
// returning nil when specType is neither.
func (p *bindingSpecFactory) structSpec(
	specType reflect.Type,
) (*bindingSpec, error) {
	if specType.Kind() != reflect.Pointer {
		return nil, nil
	}
	at := specType.Elem()
	if at.Kind() != reflect.Struct ||
		(at.Name() != "" && !at.Implements(definesBindingGroup)) {
		return nil, nil
	}
	spec := &bindingSpec{}
	if err := parseSpec(at, spec, p.parsers); err != nil {
		return nil, err
	}
	spec.arg = zeroArg{} // spec is just a placeholder
	return spec, nil
}

// addCallbackPolicies adds the policies of any further callback arguments.
func (p *bindingSpecFactory) addCallbackPolicies(
	spec *bindingSpec,
	typ reflect.Type,
	minArgs int,
) {
	for i := minArgs; i < typ.NumIn(); i++ {
		argType := typ.In(i)
		if argType.Kind() == reflect.Interface || !argType.Implements(callbackType) {
			continue
		}
		policy := p.policyOf(argType)
		if !slices.ContainsFunc(spec.policies, func(pk policyKey) bool {
			return pk.policy == policy && pk.key == nil
		}) {
			spec.policies = append(spec.policies, policyKey{policy: policy})
		}
	}
}

func (p *bindingSpecFactory) policyOf(
	callbackType reflect.Type,
) Policy {
	if p.cache == nil {
		p.cache = make(map[reflect.Type]Policy)
	} else if policy, ok := p.cache[callbackType]; ok {
		return policy
	}
	policy := reflect.Zero(callbackType).Interface().(Callback).Policy()
	p.cache[callbackType] = policy
	return policy
}

func (p *bindingSpecFactory) parse(
	index int,
	field *reflect.StructField,
	binding any,
	_ ...reflect.StructTag,
) (bound bool, err error) {
	typ := field.Type
	if cb := internal.CoerceToPtr(typ, callbackType); cb != nil {
		if typ.Kind() == reflect.Interface {
			return false, fmt.Errorf("callback cannot be an interface: %v", typ)
		}
		bound = true
		if b, ok := binding.(interface {
			addPolicy(Policy, *reflect.StructField) error
		}); ok {
			policy := p.policyOf(cb)
			if inv := b.addPolicy(policy, field); inv != nil {
				err = fmt.Errorf("parse: %v at index %v failed: %w", typ, index, inv)
			}
		}
	}
	return bound, err
}

func parseSpec(
	source reflect.Type,
	spec any,
	parsers []BindingParser,
) (err error) {
	if err = parseStruct(source, spec, parsers); err == nil {
		if b, ok := spec.(interface {
			complete() error
		}); ok {
			err = b.complete()
		}
	}
	return
}

func parseStruct(
	typ reflect.Type,
	binding any,
	parsers []BindingParser,
	tags ...reflect.StructTag,
) (err error) {
	metadataOwner, _ := binding.(interface {
		addMetadata(metadata any) error
	})
	fieldIdx := -1
NextField:
	for field := range typ.Fields() {
		fieldIdx++
		bound := false
		fieldType := field.Type
		if fieldType == bindingGroupType {
			continue
		}
		if fieldType.Kind() == reflect.Struct && fieldType.Implements(definesBindingGroup) {
			newTags := tags
			if tag := field.Tag; tag != "" {
				newTags = append(newTags, tag)
			}
			if inv := parseStruct(fieldType, binding, parsers, newTags...); inv != nil {
				err = errors.Join(err, inv)
			}
			continue
		}
		for _, parser := range parsers {
			if b, inv := parser.parse(fieldIdx, &field, binding, tags...); inv != nil {
				err = errors.Join(err, inv)
				continue NextField
			} else if b {
				bound = true
				break
			}
		}
		if !bound && metadataOwner != nil {
			tag := internal.MergeStructTagsWith(field.Tag, tags...)
			if inv := addMetadata(field.Type, tag, metadataOwner); inv != nil {
				err = errors.Join(err, inv)
			}
		}
	}
	return err
}

func parseFilters(
	index int,
	field *reflect.StructField,
	binding any,
	tags ...reflect.StructTag,
) (bound bool, err error) {
	typ := field.Type
	if filter := internal.CoerceToPtr(typ, filterType); filter != nil {
		bound = true
		if b, ok := binding.(interface {
			addFilterProvider(FilterProvider) error
		}); ok {
			spec := filterSpec{filter, false, -1}
			if f, ok := field.Tag.Lookup(filterTag); ok {
				args := strings.SplitSeq(f, ",")
				for arg := range args {
					if arg == requiredArg {
						spec.required = true
					} else {
						if count, _ := fmt.Sscanf(arg, "order=%d", &spec.order); count > 0 {
							continue
						}
					}
				}
			}
			provider := &filterSpecProvider{spec}
			if inv := b.addFilterProvider(provider); inv != nil {
				err = fmt.Errorf(
					"parseFilters: filter spec provider %v at index %v failed: %w",
					provider, index, inv)
			}
		}
	} else if fp := internal.CoerceToPtr(typ, filterProviderType); fp != nil {
		bound = true
		if b, ok := binding.(interface {
			addFilterProvider(FilterProvider) error
		}); ok {
			tag := internal.MergeStructTagsWith(field.Tag, tags...)
			if provider, inv := internal.NewWithTag(fp, tag); inv != nil {
				err = fmt.Errorf(
					"parseFilters: new filter provider at index %v failed: %w",
					index, inv)
			} else if inv := b.addFilterProvider(provider.(FilterProvider)); inv != nil {
				err = fmt.Errorf(
					"parseFilters: filter provider %v at index %v failed: %w",
					provider, index, inv)
			}
		}
	}
	return
}

func parseConstraints(
	index int,
	field *reflect.StructField,
	binding any,
	tags ...reflect.StructTag,
) (bound bool, err error) {
	typ := field.Type
	if ct := internal.CoerceToPtr(typ, constraintType); ct != nil {
		bound = true
		if b, ok := binding.(interface {
			addConstraint(Constraint) error
		}); ok {
			tag := internal.MergeStructTagsWith(field.Tag, tags...)
			if constraint, inv := internal.NewWithTag(ct, tag); inv != nil {
				err = fmt.Errorf(
					"parseConstraints: new key at index %v failed: %w", index, inv)
			} else if inv := b.addConstraint(constraint.(Constraint)); inv != nil {
				err = fmt.Errorf(
					"parseConstraints: key %v at index %v failed: %w", constraint, index, inv)
			}
		}
	}
	return
}

func parseOptions(
	index int,
	field *reflect.StructField,
	binding any,
	_ ...reflect.StructTag,
) (bound bool, err error) {
	switch field.Type {
	case strictType:
		bound = true
		if b, ok := binding.(interface {
			setStrict(int, *reflect.StructField, bool) error
		}); ok {
			if inv := b.setStrict(index, field, true); inv != nil {
				err = errors.Join(err, fmt.Errorf(
					"parseOptions: strict field %v (%v) failed: %w",
					field.Name, index, inv))
			}
		}
	case optionalType:
		bound = true
		if b, ok := binding.(interface {
			setOptional(int, *reflect.StructField, bool) error
		}); ok {
			if inv := b.setOptional(index, field, true); inv != nil {
				err = errors.Join(err, fmt.Errorf(
					"parseOptions: optional field %v (%v) failed: %w",
					field.Name, index, inv))
			}
		}
	case noInferType:
		bound = true
		if b, ok := binding.(interface{ setNoInfer() }); ok {
			b.setNoInfer()
		}
	case skipFiltersType:
		bound = true
		if b, ok := binding.(interface {
			setSkipFilters(int, *reflect.StructField, bool) error
		}); ok {
			if inv := b.setSkipFilters(index, field, true); inv != nil {
				err = errors.Join(err, fmt.Errorf(
					"parseOptions: skipFilters on field %v (%v) failed: %w",
					field.Name, index, inv))
			}
		}
	}
	return
}

func addMetadata(
	typ reflect.Type,
	tag reflect.StructTag,
	owner interface {
		addMetadata(metadata any) error
	},
) error {
	if typ.Kind() != reflect.Pointer {
		typ = reflect.PointerTo(typ)
	}
	metadata, err := internal.NewWithTag(typ, tag)
	if metadata != nil && err == nil {
		return owner.addMetadata(metadata)
	}
	return err
}

const (
	filterTag   = "filter"
	requiredArg = "required"
)

var (
	strictType          = reflect.TypeFor[Strict]()
	optionalType        = reflect.TypeFor[Optional]()
	skipFiltersType     = reflect.TypeFor[SkipFilters]()
	noInferType         = reflect.TypeFor[NoInfer]()
	bindingGroupType    = reflect.TypeFor[BindingGroup]()
	definesBindingGroup = reflect.TypeFor[interface{ DefinesBindingGroup() }]()
	filterType          = reflect.TypeFor[Filter]()
	constraintType      = reflect.TypeFor[Constraint]()
)
