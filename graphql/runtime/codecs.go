package runtime

import (
	"context"
	"fmt"
	"reflect"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime/internal/directives"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

// ValidationSchema supplies the schema used by validation and introspection
// when a plugin changes the execution schema before linking.
func ValidationSchema(s *ast.Schema) Binding {
	return func(b *builder) {
		if s == nil || b.validation != nil {
			panic("runtime: invalid validation schema")
		}
		b.validation = s
	}
}

// ScalarFunc registers a scalar or enum with explicit marshaling and decoding
// functions. Int also accepts int64, and ID a named string type.
func ScalarFunc[T any](
	name string,
	marshal func(T) graphql.Marshaler,
	unmarshal func(any) (T, error),
) Binding {
	return func(b *builder) {
		def := b.e.Schema().Types[name]
		t := reflect.TypeFor[T]()
		if def == nil || !def.IsLeafType() || marshal == nil || unmarshal == nil ||
			b.scalars[name] != nil ||
			t.Kind() == reflect.Pointer {
			panic("runtime: invalid scalar " + name)
		}
		if def.Kind == ast.Enum {
			b.pending = append(
				b.pending,
				func(b *builder) { b.checkInputDirectives(def.Directives) },
			)
		}
		s := b.e.tables
		codec := tableimpl.NewScalar[*execution](name, marshal, unmarshal)
		replaced := (name == "Int" && t == reflect.TypeFor[int64]()) ||
			(name == "ID" && t.Kind() == reflect.String && t != reflect.TypeFor[string]())
		if def.BuiltIn && !replaced {
			if scalarTypes[name] != t {
				panic("runtime: incompatible scalar " + name)
			}
			switch name {
			case "String":
				s.Scalars.String = any(codec).(tableimpl.Scalar[*execution, string])
			case "Boolean":
				s.Scalars.Boolean = any(codec).(tableimpl.Scalar[*execution, bool])
			case "ID":
				s.Scalars.ID = any(codec).(tableimpl.Scalar[*execution, string])
			case "Int":
				s.Scalars.Int = any(codec).(tableimpl.Scalar[*execution, int])
			case "Float":
				s.Scalars.Float = any(codec).(tableimpl.Scalar[*execution, float64])
			}
		} else {
			s.RegisterType(name, (*T)(nil))
			s.RegisterOut(name+"!", codec.NonNull.Out)
			s.RegisterOut(name, codec.NullablePtr.Out)
			s.RegisterIn(name+"!", codec.InValue.In)
			s.RegisterIn(name, codec.InPtr.In)
			if t.Kind() == reflect.Map || t.Kind() == reflect.Slice {
				s.RegisterIn(
					name,
					tableimpl.InOf(func(ctx context.Context, ec *execution, v any) (T, error) {
						if v == nil {
							var zero T
							return zero, nil
						}
						return codec.InValue.Unmarshal(ctx, ec, v)
					}).In,
				)
				s.RegisterOut(
					name,
					tableimpl.OutOf(
						func(ctx context.Context, ec *execution, sel ast.SelectionSet, v T) graphql.Marshaler {
							if reflect.ValueOf(v).IsNil() {
								return graphql.Null
							}
							return codec.Nullable.Marshal(ctx, ec, sel, v)
						},
					).Out,
				)
			}
			s.RegisterOut(
				"["+name+"!]",
				tableimpl.ListOut(
					codec.NonNull.Marshal,
					tableimpl.ListOptions{Nullable: true, ElemNonNull: true, Leaf: true},
				),
			)
		}
		b.scalars[name] = t
		if b.scalarFuncs == nil {
			b.scalarFuncs = map[string]*scalarCodecs{}
		}
		b.scalarFuncs[name] = codecsOf(&codec)
	}
}

// MapObject binds a string-keyed Go map to an object with nullable string fields.
func MapObject[M ~map[string]any](name string) Binding {
	return func(b *builder) {
		def := b.e.Schema().Types[name]
		if def == nil || def.Kind != ast.Object {
			panic("runtime: invalid map object " + name)
		}
		if b.explicit == nil {
			b.explicit = map[string]bool{}
		}
		b.explicit[name] = true
		var obj tableimpl.Object[*execution]
		for _, f := range def.Fields {
			if g, _ := directives.ParseGoField(f.Directives.ForName("goField")); g.Batch {
				panic("runtime: MapObject cannot batch " + name + "." + f.Name)
			}
			if f.Type.String() != "String" {
				panic("runtime: expected nullable string " + name + "." + f.Name)
			}
		}
		obj.InitSparse(
			b.e.tables,
			name,
			func(_ context.Context, _ *execution, o any, i int, _ map[string]any) (any, error) {
				field := def.Fields[i].Name
				switch v := o.(map[string]any)[field].(type) {
				case string:
					return &v, nil
				case *string:
					return v, nil
				case nil:
					return (*string)(nil), nil
				default:
					return nil, fmt.Errorf("unexpected type %T for field %s", v, field)
				}
			},
			nil,
			nil,
		)
		b.e.tables.RegisterOut(
			name,
			tableimpl.OutOf(
				func(ctx context.Context, ec *execution, sel ast.SelectionSet, v M) graphql.Marshaler {
					if v == nil {
						return graphql.Null
					}
					return obj.Marshal(ctx, ec, sel, map[string]any(v))
				},
			).Out,
		)
	}
}

// QueryReference serves a field returning a fresh query root.
func QueryReference[T any](parent, name string) Binding {
	return queryReference[T](parent, name, false)
}

// BatchQueryReference preserves the resolver metadata of a query root
// marked @goField(batch: true). The root itself needs no batch lookup.
func BatchQueryReference[T any](parent, name string) Binding {
	return queryReference[T](parent, name, true)
}

func queryReference[T any](parent, name string, batch bool) Binding {
	return func(b *builder) {
		if batch {
			if b.batchRefs == nil {
				b.batchRefs = make(map[string]bool)
			}
			b.batchRefs[parent+"."+name] = true
		}
		q := &b.e.query
		b.fields[parent] = append(b.fields[parent], tableimpl.Field[*execution]{
			Name:       name,
			IsResolver: batch,
			Resolve:    func(context.Context, *execution, any, int, map[string]any) (any, error) { return *new(T), nil },
			Out: tableimpl.OutOf(
				func(ctx context.Context, ec *execution, sel ast.SelectionSet, _ T) graphql.Marshaler {
					return q.Marshal(ctx, ec, sel, nil)
				},
			).Out,
		})
	}
}
