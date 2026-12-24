package runtime

import (
	"reflect"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime/internal/directives"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

// A goField type is a constraint on an existing model field. The field's
// own codec handles the entire value, including a named slice.
func (b *builder) fieldType(
	parent string,
	f *ast.FieldDefinition,
	model reflect.Type,
	input bool,
) any {
	name := b.fieldTypeName(f)
	if name == "" {
		return nil
	}
	var t reflect.Type
	if input {
		slot, _ := b.modelField(parent, f, model)
		t = model.Field(slot).Type
	} else {
		t = b.objectField(parent, f, model)
	}
	base := t
	if t.Kind() == reflect.Pointer {
		base = t.Elem()
	}
	valid := b.leaf(f.Type) && len(f.Arguments) == 0 && typeMatches(name, f.Type, t)
	if valid && base == withoutPointer(b.goType(f.Type, input)) {
		// The type registered for the whole schema needs no codec of its own.
		return nil
	}
	if input {
		valid = valid && reflect.PointerTo(base).Implements(reflect.TypeFor[graphql.Unmarshaler]())
	} else {
		valid = valid && t.Implements(reflect.TypeFor[graphql.Marshaler]())
	}
	if !valid {
		return nil
	}
	return typeOf(t)
}

func (b *builder) fieldTypeName(f *ast.FieldDefinition) string {
	if b.directives["goField"] {
		return ""
	}
	return directives.FieldType(f.Directives.ForName("goField"))
}

func typeMatches(name string, typ *ast.Type, t reflect.Type) bool {
	pointer := t.Kind() == reflect.Pointer
	if pointer {
		t = t.Elem()
	}
	return t.PkgPath() != "" &&
		directives.TypeMatches(
			name,
			t.PkgPath()+"."+t.Name(),
			pointer,
			t.Kind() == reflect.Slice,
			typ,
		)
}

// result checks the Go type a resolver returns. It reports the type to derive
// the marshaler from when the value marshals itself, or nil for the type
// registered for the whole schema. A type in @goField only shapes the model.
func (b *builder) result(f *ast.FieldDefinition, t reflect.Type) (any, bool) {
	if b.values[f.Type.NamedType] != nil && f.Type.NonNull &&
		t == reflect.TypeOf(b.objects[f.Type.NamedType]).Elem() {
		return typeOf(t), true
	}
	if b.ownCodec(f.Type, t) {
		return typeOf(t), true
	}
	return nil, b.goType(f.Type, false) == t
}

// ownCodec reports whether t marshals and unmarshals itself. The generator
// binds such a type to any scalar or enum field, whatever Go type the schema
// uses for the same GraphQL type elsewhere.
func (b *builder) ownCodec(typ *ast.Type, t reflect.Type) bool {
	return b.leaf(typ) && t.Implements(reflect.TypeFor[graphql.Marshaler]()) &&
		(t.Implements(reflect.TypeFor[graphql.Unmarshaler]()) || reflect.PointerTo(t).Implements(reflect.TypeFor[graphql.Unmarshaler]())) &&
		t != b.goType(typ, false)
}

// scalarCodecs holds the codecs of a scalar that needs functions, for a value
// and for a pointer to it.
type scalarCodecs struct {
	value                 reflect.Type
	out                   map[codecKey]*tableimpl.Out[*execution]
	in, inPtr, inOptional *tableimpl.In[*execution]
}

type codecKey struct{ nonNull, pointer bool }

func codecsOf[V any](s *tableimpl.Scalar[*execution, V]) *scalarCodecs {
	return &scalarCodecs{
		value: reflect.TypeFor[V](),
		out: map[codecKey]*tableimpl.Out[*execution]{
			{true, false}: s.NonNull.Out, {false, false}: s.Nullable.Out,
			{true, true}: s.NonNullPtr.Out, {false, true}: s.NullablePtr.Out,
		},
		in: s.InValue.In, inPtr: s.InNonNullPtr.In, inOptional: s.InPtr.In,
	}
}

// codecs returns nil for a scalar or enum that marshals itself.
func (b *builder) codecs(name string) *scalarCodecs {
	if c := b.scalarFuncs[name]; c != nil {
		return c
	}
	if b.scalars[name] != nil && scalarTypes[name] == nil {
		return nil
	}
	s := &b.e.tables.Scalars
	switch name {
	case "String":
		return codecsOf(&s.String)
	case "ID":
		return codecsOf(&s.ID)
	case "Int":
		return codecsOf(&s.Int)
	case "Float":
		return codecsOf(&s.Float)
	case "Boolean":
		return codecsOf(&s.Boolean)
	}
	return nil
}

func (b *builder) variant(name string, t reflect.Type) *scalarCodecs {
	if b.auto == nil {
		return nil
	}
	return b.auto.variants[name][withoutPointer(t)]
}

// fieldOut returns the marshaler of a field whose Go type differs from the one
// of the schema only in a pointer, such as a string for a nullable String.
func (b *builder) fieldOut(typ *ast.Type, t reflect.Type) *tableimpl.Out[*execution] {
	if c := b.variant(typ.NamedType, t); c != nil {
		return c.out[codecKey{typ.NonNull, t.Kind() == reflect.Pointer}]
	}
	c := b.codecs(typ.NamedType)
	if c == nil || withoutPointer(t) != c.value {
		return nil
	}
	return c.out[codecKey{typ.NonNull, t.Kind() == reflect.Pointer}]
}

// fieldIn is fieldOut for an input field. A value holds null as its zero value.
func (b *builder) fieldIn(typ *ast.Type, t reflect.Type) *tableimpl.In[*execution] {
	if typ.Elem != nil && t.Kind() == reflect.Slice && t.Name() == "" {
		if elem := b.fieldIn(typ.Elem, t.Elem()); elem != nil {
			return b.e.tables.ListIn(typ, t, elem)
		}
		return nil
	}
	c := b.variant(typ.NamedType, t)
	if c == nil {
		c = b.codecs(typ.NamedType)
	}
	switch {
	case c == nil || withoutPointer(t) != c.value:
		return nil
	case t.Kind() != reflect.Pointer:
		return c.in
	case typ.NonNull:
		return c.inPtr
	}
	return c.inOptional
}

// pointerVariant reports whether got differs from want only in pointers. The
// generator ignores them when it matches a model, and its own models hold a
// required input object as a pointer.
func (b *builder) pointerVariant(typ *ast.Type, got, want reflect.Type) bool {
	if got == want {
		return false
	}
	got, want = withoutPointer(got), withoutPointer(want)
	for got.Kind() == reflect.Slice && want.Kind() == reflect.Slice && got.Name() == "" {
		got, want = withoutPointer(got.Elem()), withoutPointer(want.Elem())
	}
	if got != want {
		return false
	}
	if b.leaf(typ) {
		return b.codecs(typ.Name()) == nil
	}
	return b.inputs[typ.Name()] == got && got.Kind() == reflect.Struct
}

func withoutPointer(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Pointer {
		return t.Elem()
	}
	return t
}

func (b *builder) leaf(typ *ast.Type) bool {
	return b.e.Schema().Types[typ.Name()].IsLeafType()
}

func typeOf(t reflect.Type) any { return reflect.Zero(reflect.PointerTo(t)).Interface() }
