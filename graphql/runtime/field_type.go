package runtime

import (
	"reflect"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime/internal/directives"
)

// A goField type is a constraint on an existing model field. The field's
// own codec handles the entire value, including a named slice.
func (b *builder) fieldType(parent string, f *ast.FieldDefinition, model reflect.Type, input bool) any {
	name := directives.FieldType(f.Directives.ForName("goField"))
	if name == "" || b.directives["goField"] {
		return nil
	}
	slot, _ := b.modelField(parent, f, model)
	t := model.Field(slot).Type
	base := t
	if t.Kind() == reflect.Pointer {
		base = t.Elem()
	}
	def := b.e.Schema().Types[f.Type.Name()]
	valid := (def.Kind == ast.Scalar || def.Kind == ast.Enum) && len(f.Arguments) == 0 &&
		base.PkgPath() != "" && base.PkgPath()+"."+base.Name() == name &&
		(f.Type.Elem != nil) == (base.Kind() == reflect.Slice) &&
		(t.Kind() == reflect.Pointer) == (!f.Type.NonNull && base.Kind() != reflect.Slice)
	if input {
		valid = valid && reflect.PointerTo(base).Implements(reflect.TypeFor[graphql.Unmarshaler]())
	} else {
		valid = valid && t.Implements(reflect.TypeFor[graphql.Marshaler]())
	}
	if !valid {
		panic("runtime: incompatible @goField type " + name + " on " + parent + "." + f.Name)
	}
	return reflect.Zero(reflect.PointerTo(t)).Interface()
}
