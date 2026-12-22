package runtime

import (
	"reflect"
	"slices"
)

// Objects registers a group of object models. T is a struct whose exported
// field names are GraphQL type names and whose field types are *Model.
// Each stored field must take arguments on every object in the group.
// Use Object and StoredField for exceptions.
func Objects[T any](stored ...string) Binding {
	return modelGroup(reflect.TypeFor[T](), false, slices.Clone(stored))
}

// Inputs registers input models described by the exported *Model fields
// of T. The field names are the GraphQL input names. No T is allocated.
func Inputs[T any]() Binding {
	return modelGroup(reflect.TypeFor[T](), true, nil)
}

// Keep per-model calls out of the application's compiled registration code.
func modelGroup(t reflect.Type, input bool, stored []string) Binding {
	return func(b *builder) {
		if t.Kind() != reflect.Struct {
			panic("runtime: model group must be a struct")
		}
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() || f.Type.Kind() != reflect.Pointer {
				panic("runtime: expected exported pointer field in model group: " + f.Name)
			}
			if input {
				inputBinding(f.Name, reflect.Zero(f.Type).Interface())(b)
				continue
			}
			objectBinding(f.Name, reflect.Zero(reflect.PointerTo(f.Type)).Interface())(b)
			for _, name := range stored {
				StoredField(f.Name, name)(b)
			}
		}
	}
}
