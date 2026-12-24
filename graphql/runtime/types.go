package runtime

import (
	"reflect"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
)

// Interface binds a GraphQL interface to a Go interface implemented by its object models.
func Interface[I any](name string) Binding { return abstractType[I](name, ast.Interface) }

// Union binds a GraphQL union to a Go interface implemented by its member models.
func Union[I any](name string) Binding { return abstractType[I](name, ast.Union) }

func abstractType[I any](name string, kind ast.DefinitionKind) Binding {
	return func(b *builder) {
		def := b.e.Schema().Types[name]
		t := reflect.TypeFor[I]()
		if b.abstract == nil || def == nil || def.Kind != kind || t.Kind() != reflect.Interface ||
			b.abstract[name] != nil {
			panic("runtime: invalid abstract type " + name)
		}
		b.abstract[name] = t
		b.e.tables.RegisterType(name, (*I)(nil))
	}
}

func (b *builder) validateAbstractTypes() {
	s := b.e.Schema()
	for name, t := range b.abstract {
		b.checkTypeDirectives(s.Types[name])
		seen := map[reflect.Type]bool{}
		for _, obj := range s.GetPossibleTypes(s.Types[name]) {
			if obj.Kind != ast.Object {
				continue
			}
			zero := b.objects[obj.Name]
			if zero == nil || !reflect.TypeOf(zero).Elem().Implements(t) {
				panic("runtime: " + obj.Name + " must implement " + name)
			}
			typ := reflect.TypeOf(zero).Elem()
			if seen[typ] {
				panic("runtime: ambiguous model " + typ.String() + " for " + name)
			}
			seen[typ] = true
		}
	}
}

// Scalar binds a custom scalar whose value marshals itself and whose pointer
// implements graphql.Unmarshaler. Nullable references use *T.
func Scalar[T graphql.Marshaler](name string) Binding {
	return leaf[T](name, ast.Scalar)
}

// Enum binds a GraphQL enum to a self-marshaling value. Its pointer must
// implement graphql.Unmarshaler and reject unknown enum values.
func Enum[T graphql.Marshaler](name string) Binding {
	return leaf[T](name, ast.Enum)
}

func leaf[T graphql.Marshaler](name string, kind ast.DefinitionKind) Binding {
	return func(b *builder) {
		def := b.e.Schema().Types[name]
		t := reflect.TypeFor[T]()
		if b.scalars == nil || def == nil || def.Kind != kind || def.BuiltIn ||
			b.scalars[name] != nil ||
			t.Kind() == reflect.Pointer ||
			!reflect.PointerTo(t).Implements(reflect.TypeFor[graphql.Unmarshaler]()) {
			if kind == ast.Enum {
				panic("runtime: invalid enum " + name)
			}
			panic("runtime: invalid scalar " + name)
		}
		b.pending = append(b.pending, func(b *builder) { b.checkInputDirectives(def.Directives) })
		b.scalars[name] = t
		b.e.tables.RegisterType(name, (*T)(nil))
	}
}
