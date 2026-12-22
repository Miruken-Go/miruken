package stdjson

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"reflect"

	"github.com/miruken-go/miruken"
	"github.com/miruken-go/miruken/api"
	"github.com/miruken-go/miruken/creates"
	"github.com/miruken-go/miruken/internal"
	"github.com/miruken-go/miruken/maps"
)

type (
	// typeContainer customizes JSON standard serialization to
	// emit type field information needed to support polymorphism.
	typeContainer struct {
		v        any
		typInfo  string
		naming   KeyNaming
		composer miruken.Handler
	}
)

var (
	// KnownTypeFields holds the list of JSON property names
	// that can contain type discriminators.
	KnownTypeFields = []string{"$type", "@type"}

	// KnownValuesFields holds the list of JSON property names
	// that can contain values for discriminated arrays.
	KnownValuesFields = []string{"$values", "@values"}
)

func (c *typeContainer) typeInfo() *maps.Format {
	if typeInfo := c.typInfo; len(typeInfo) > 0 {
		return maps.To(typeInfo, nil)
	}
	return api.ToTypeInfo
}

func (c *typeContainer) child(v any) *typeContainer {
	return &typeContainer{v, c.typInfo, c.naming, c.composer}
}

func (c *typeContainer) MarshalJSON() ([]byte, error) {
	var (
		byt []byte
		err error
	)
	if typ := reflect.TypeOf(c.v); typ != nil && typ.Kind() == reflect.Slice {
		byt, err = c.marshalSlice(typ)
	} else {
		byt, err = marshalLeaf(c.v, c.naming)
	}
	if err != nil || len(byt) == 0 {
		return byt, err
	}
	switch byt[0] {
	case '{':
		typeInfo, _, _, err := maps.Out[api.TypeFieldInfo](c.composer, c.v, c.typeInfo())
		if err != nil {
			return nil, err
		}
		out := make([]byte, 0, len(byt)+len(typeInfo.TypeField)+len(typeInfo.TypeValue)+8)
		out = append(out, '{')
		if out, err = appendMember(out, typeInfo.TypeField, typeInfo.TypeValue); err != nil {
			return nil, err
		}
		if len(byt) > 2 { // non-empty object
			out = append(out, ',')
		}
		return append(out, byt[1:]...), nil
	case '[':
		typeInfo, _, _, err := maps.Out[api.TypeFieldInfo](c.composer, c.v, c.typeInfo())
		if err != nil {
			return nil, err
		}
		out := make([]byte, 0, len(byt)+len(typeInfo.TypeField)+len(typeInfo.TypeValue)+len(typeInfo.ValuesField)+12)
		out = append(out, '{')
		if out, err = appendMember(out, typeInfo.TypeField, typeInfo.TypeValue); err != nil {
			return nil, err
		}
		out = append(out, ',')
		if out, err = jsontext.AppendQuote(out, typeInfo.ValuesField); err != nil {
			return nil, err
		}
		out = append(out, ':')
		out = append(out, byt...)
		return append(out, '}'), nil
	}
	return byt, nil
}

// marshalSlice encodes each element separately so that elements whose
// dynamic type differs from the slice's element type carry their own type.
func (c *typeContainer) marshalSlice(typ reflect.Type) ([]byte, error) {
	et := typ.Elem()
	s := reflect.ValueOf(c.v)
	out := make([]byte, 0, 2+s.Len()*16)
	out = append(out, '[')
	for i := range s.Len() {
		if i > 0 {
			out = append(out, ',')
		}
		var (
			elemJson []byte
			err      error
		)
		elem := s.Index(i).Interface()
		if internal.IsAny(et) || reflect.TypeOf(elem) != et {
			elemJson, err = c.child(elem).MarshalJSON()
		} else {
			elemJson, err = marshalLeaf(elem, c.naming)
		}
		if err != nil {
			return nil, fmt.Errorf("can't marshal array index %d: %w", i, err)
		}
		out = append(out, elemJson...)
	}
	return append(out, ']'), nil
}

func appendMember(dst []byte, name, value string) ([]byte, error) {
	dst, err := jsontext.AppendQuote(dst, name)
	if err != nil {
		return nil, err
	}
	dst = append(dst, ':')
	return jsontext.AppendQuote(dst, value)
}

func (c *typeContainer) UnmarshalJSON(data []byte) error {
	switch jsontext.Value(data).Kind() {
	case '[':
		return c.unmarshalSlice(data)
	case '{':
		return c.unmarshalObject(data)
	}
	return json.Unmarshal(data, c.v, decodeOptions)
}

func (c *typeContainer) unmarshalSlice(data []byte) error {
	var raw []jsontext.Value
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var arr reflect.Value
	typ := reflect.Indirect(reflect.ValueOf(c.v)).Type()
	if typ.Kind() == reflect.Slice {
		arr = reflect.MakeSlice(typ, len(raw), len(raw))
	} else {
		arr = reflect.ValueOf(make([]any, len(raw)))
	}
	for i, elem := range raw {
		tc := c.child(arr.Index(i).Addr().Interface()) // &arr[i]
		if err := json.Unmarshal(elem, tc, decodeOptions); err != nil {
			return fmt.Errorf("can't unmarshal array index %d: %w", i, err)
		}
	}
	internal.CopyIndirect(arr.Interface(), c.v)
	return nil
}

func (c *typeContainer) unmarshalObject(data []byte) error {
	typeField, typeId, values, err := scanDiscriminator(data)
	if err != nil {
		return err
	}
	if typeField == "" {
		if late, ok := c.v.(*api.Late); ok {
			return json.Unmarshal(data, &late.Value, decodeOptions)
		}
		return json.Unmarshal(data, c.v, decodeOptions)
	}
	if typeId == "" {
		return fmt.Errorf("empty type id for field %q", typeField)
	}
	v, _, err := creates.Key[any](c.composer, typeId)
	if err != nil {
		return &api.UnknownTypeIdError{TypeId: typeId, Cause: err}
	}
	vm := v
	if values != nil {
		data = values
		vm = c.child(v)
	}
	if err := json.Unmarshal(data, vm, decodeOptions); err != nil {
		return err
	}
	if late, ok := c.v.(*api.Late); ok {
		late.Value = v
	} else {
		internal.CopyIndirect(v, c.v)
	}
	return nil
}

// scanDiscriminator makes a single pass over the members of a JSON object
// looking for a type discriminator and its (optional) values field.  Every
// other member is skipped without being materialized.  typeField is empty
// when the object carries no discriminator.
func scanDiscriminator(data []byte) (typeField, typeId string, values []byte, err error) {
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	if _, err = dec.ReadToken(); err != nil { // '{'
		return
	}
	typePriority := len(KnownTypeFields)
	var typeRaw jsontext.Value
	for dec.PeekKind() == '"' {
		var name jsontext.Token
		if name, err = dec.ReadToken(); err != nil {
			return
		}
		key := name.String()
		if i := indexOf(KnownTypeFields, key); i >= 0 {
			if i < typePriority {
				var v jsontext.Value
				if v, err = dec.ReadValue(); err != nil {
					return
				}
				typePriority, typeField, typeRaw = i, key, bytes.Clone(v)
			} else if err = dec.SkipValue(); err != nil {
				return
			}
		} else if indexOf(KnownValuesFields, key) >= 0 {
			var v jsontext.Value
			if v, err = dec.ReadValue(); err != nil {
				return
			}
			values = bytes.Clone(v)
		} else if err = dec.SkipValue(); err != nil {
			return
		}
	}
	if typeField != "" {
		err = json.Unmarshal(typeRaw, &typeId)
	}
	return
}

func indexOf(names []string, name string) int {
	for i, n := range names {
		if n == name {
			return i
		}
	}
	return -1
}
