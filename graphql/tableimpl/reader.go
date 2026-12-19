package tableimpl

import (
	"context"
	"fmt"
	"reflect"
	"strings"
)

// linkReader uses typed accessors to avoid copying addressable fields into
// new allocations for values such as booleans and small integers. Match the
// exact type so a named scalar keeps its methods and dynamic type.
func linkReader(t reflect.Type) func(reflect.Value) any {
	switch t {
	case reflect.TypeFor[bool]():
		return func(v reflect.Value) any { return v.Bool() }
	case reflect.TypeFor[int]():
		return func(v reflect.Value) any { return int(v.Int()) }
	case reflect.TypeFor[int8]():
		return func(v reflect.Value) any { return int8(v.Int()) }
	case reflect.TypeFor[int16]():
		return func(v reflect.Value) any { return int16(v.Int()) }
	case reflect.TypeFor[int32]():
		return func(v reflect.Value) any { return int32(v.Int()) }
	case reflect.TypeFor[int64]():
		return func(v reflect.Value) any { return v.Int() }
	case reflect.TypeFor[uint]():
		return func(v reflect.Value) any { return uint(v.Uint()) }
	case reflect.TypeFor[uint8]():
		return func(v reflect.Value) any { return uint8(v.Uint()) }
	case reflect.TypeFor[uint16]():
		return func(v reflect.Value) any { return uint16(v.Uint()) }
	case reflect.TypeFor[uint32]():
		return func(v reflect.Value) any { return uint32(v.Uint()) }
	case reflect.TypeFor[uint64]():
		return func(v reflect.Value) any { return v.Uint() }
	case reflect.TypeFor[uintptr]():
		return func(v reflect.Value) any { return uintptr(v.Uint()) }
	case reflect.TypeFor[float32]():
		return func(v reflect.Value) any { return float32(v.Float()) }
	case reflect.TypeFor[float64]():
		return func(v reflect.Value) any { return v.Float() }
	case reflect.TypeFor[complex64]():
		return func(v reflect.Value) any { return complex64(v.Complex()) }
	case reflect.TypeFor[complex128]():
		return func(v reflect.Value) any { return v.Complex() }
	case reflect.TypeFor[string]():
		return func(v reflect.Value) any { return v.String() }
	default:
		return reflect.Value.Interface
	}
}

// linkStruct maps schema indices to struct positions once, before serving requests.
func (o *Object[EC]) linkStruct(t reflect.Type) {
	slots := make([]int, len(o.fields))
	readers := make([]func(reflect.Value) any, len(o.fields))
	for i, f := range o.fields {
		if f.ResolveBatch != nil {
			continue
		}
		slot := -1
		for j := range t.NumField() {
			sf := t.Field(j)
			if sf.IsExported() && strings.EqualFold(sf.Name, f.Name) {
				if slot >= 0 {
					panic(
						fmt.Sprintf(
							"tableimpl:ambiguous Go field for %s.%s in %s",
							o.Name,
							f.Name,
							t,
						),
					)
				}
				slot = j
			}
		}
		if slot < 0 {
			panic(fmt.Sprintf("tableimpl:missing Go field for %s.%s in %s", o.Name, f.Name, t))
		}
		slots[i] = slot
		readers[i] = linkReader(t.Field(slot).Type)
	}
	o.resolver = func(_ context.Context, _ EC, obj any, index int, _ map[string]any) (any, error) {
		v := reflect.ValueOf(obj).Elem().Field(slots[index])
		return readers[index](v), nil
	}
}
