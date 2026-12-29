package stdjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/Rican7/conjson/transform"
	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/creates"
	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/maps"
)

type (
	// typeContainer customizes JSON standard serialization to
	// emit type field information needed to support polymorphism.
	typeContainer struct {
		v        any
		typInfo  string
		trans    []transform.Transformer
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
	if typeInfo := c.typInfo; typeInfo != "" {
		return maps.To(typeInfo, nil)
	}
	return api.ToTypeInfo
}

//nolint:cyclop // runs on every dispatch or request; kept whole for speed
func (c *typeContainer) MarshalJSON() ([]byte, error) {
	v := c.v
	typ := reflect.TypeOf(v)
	if typ != nil && typ.Kind() == reflect.Slice {
		et := typ.Elem()
		s := reflect.ValueOf(v)
		arr := make([]*json.RawMessage, 0, s.Len())
		for i := range s.Len() {
			var b bytes.Buffer
			writer := io.Writer(&b)
			enc := json.NewEncoder(writer)
			elem := s.Index(i).Interface()
			if internal.IsAny(et) || reflect.TypeOf(elem) != et {
				elem = &typeContainer{
					v:        elem,
					typInfo:  c.typInfo,
					trans:    c.trans,
					composer: c.composer,
				}
			}
			if err := enc.Encode(elem); err != nil {
				return nil, fmt.Errorf("can't marshal array index %d: %w", i, err)
			}
			arr = append(arr, new(json.RawMessage(b.Bytes())))
		}
		v = arr
	}
	vm := v
	if trans := c.trans; len(trans) > 0 {
		vm = &transformer{v, trans}
	}
	byt, err := json.Marshal(vm)
	if err != nil || len(byt) == 0 {
		return byt, err
	}
	switch byt[0] {
	case '{':
		typeInfo, _, _, err := maps.Out[api.TypeFieldInfo](c.composer, v, c.typeInfo())
		if err != nil {
			return nil, err
		}
		var comma string
		if len(byt) > 1 && byt[1] != '}' {
			comma = ","
		}
		typeProperty := fmt.Appendf(nil, "%q:%q%s", typeInfo.TypeField, typeInfo.TypeValue, comma)
		byt = append(byt, typeProperty...)
		copy(byt[len(typeProperty)+1:], byt[1:])
		copy(byt[1:], typeProperty)
	case '[':
		typeInfo, _, _, err := maps.Out[api.TypeFieldInfo](c.composer, c.v, c.typeInfo())
		if err != nil {
			return nil, err
		}
		var sb strings.Builder
		sb.WriteString("{\"")
		sb.WriteString(typeInfo.TypeField)
		sb.WriteString("\":\"")
		sb.WriteString(typeInfo.TypeValue)
		sb.WriteString("\",\"")
		sb.WriteString(typeInfo.ValuesField)
		sb.WriteString("\":")
		sb.Write(byt)
		sb.WriteString("}")
		byt = []byte(sb.String())
	}
	return byt, nil
}

//nolint:cyclop // runs on every dispatch or request; kept whole for speed
func (c *typeContainer) UnmarshalJSON(data []byte) error {
	var fields map[string]*json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		if me, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
			if me.Value == "array" {
				var raw []*json.RawMessage
				if err = json.Unmarshal(data, &raw); err == nil {
					var arr reflect.Value
					typ := reflect.Indirect(reflect.ValueOf(c.v)).Type()
					if typ.Kind() == reflect.Slice {
						arr = reflect.MakeSlice(typ, len(raw), len(raw))
					} else {
						arr = reflect.ValueOf(make([]any, len(raw)))
					}
					for i, elem := range raw {
						r := bytes.NewReader(*elem)
						dec := json.NewDecoder(r)
						tc := typeContainer{
							v:        arr.Index(i).Addr().Interface(), // &arr[0]
							typInfo:  c.typInfo,
							trans:    c.trans,
							composer: c.composer,
						}
						if derr := dec.Decode(&tc); derr != nil {
							return fmt.Errorf("can't unmarshal array index %d: %w", i, derr)
						}
					}
					internal.CopyIndirect(arr.Interface(), c.v)
				}
			} else {
				return json.Unmarshal(data, c.v)
			}
		}
		return err
	}
	var (
		field     string
		typeIDRaw *json.RawMessage
	)
	for _, field = range KnownTypeFields {
		if typeIDRaw = fields[field]; typeIDRaw != nil {
			break
		}
	}
	if typeIDRaw == nil {
		if late, ok := c.v.(*api.Late); ok {
			if err := json.Unmarshal(data, &late.Value); err != nil {
				return err
			}
			return nil
		}
		return json.Unmarshal(data, c.v)
	}
	var typeID string
	if err := json.Unmarshal(*typeIDRaw, &typeID); err != nil {
		return err
	} else if typeID == "" {
		return fmt.Errorf("empty type id for field %q", field)
	}
	v, _, err := creates.Key[any](c.composer, typeID)
	if err != nil {
		return &api.UnknownTypeIDError{TypeID: typeID, Cause: err}
	}
	vm := v
	for _, field = range KnownValuesFields {
		if values := fields[field]; values != nil {
			data = *values
			vm = &typeContainer{
				v:        v,
				typInfo:  c.typInfo,
				trans:    c.trans,
				composer: c.composer,
			}
		}
	}
	if trans := c.trans; len(trans) > 0 {
		vm = &transformer{vm, trans}
	}
	if err := json.Unmarshal(data, vm); err != nil {
		return err
	}

	if late, ok := c.v.(*api.Late); ok {
		late.Value = v
	} else {
		internal.CopyIndirect(v, c.v)
	}
	return nil
}
