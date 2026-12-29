package playvalidator

import "reflect"

// isStruct reports whether val is a struct or a pointer to one.
func isStruct(val any) bool {
	if val == nil {
		return false
	}
	v := reflect.ValueOf(val)
	if v.Kind() == reflect.Pointer && !v.IsNil() {
		v = v.Elem()
	}
	return v.Kind() == reflect.Struct
}
