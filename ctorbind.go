package miruken

import (
	"reflect"

	"github.com/miruken-go/miruken/v2/promise"
)

type (
	// ConstructorBinder creates constructor Binding's.
	ConstructorBinder interface {
		NewCtorBinding(
			typ reflect.Type,
			ctor *reflect.Method,
			inits []*reflect.Method,
			spec *bindingSpec,
			key any,
		) (Binding, error)
	}

	// CtorBinding provides instances through logical construction.
	CtorBinding struct {
		BindingBase
		typ reflect.Type
		key any
	}
)

func (b *CtorBinding) Key() any {
	if key := b.key; key != nil {
		return key
	}
	return b.typ
}

func (b *CtorBinding) Strict() bool {
	return false
}

func (b *CtorBinding) Exported() bool {
	return false
}

func (b *CtorBinding) LogicalOutputType() reflect.Type {
	return b.typ
}

func (b *CtorBinding) Invoke(
	ctx HandleContext,
	initArgs ...any,
) ([]any, *promise.Promise[[]any], error) {
	// CtorBinding's will be called on existing
	// handlers if present.  This would result in an
	// additional and unexpected instance created.
	// This situation can be detected if the handler is
	// the same type created by this binding.  If it is,
	// the creation will be skipped.  Otherwise, a true
	// construction is desired.
	typ := b.typ
	if reflect.TypeOf(ctx.Handler) == typ {
		return nil, nil, nil
	}
	var receiver any
	if typ.Kind() == reflect.Pointer {
		receiver = reflect.New(typ.Elem()).Interface()
	} else {
		receiver = reflect.New(typ).Elem().Interface()
	}
	return []any{receiver}, nil, nil
}
