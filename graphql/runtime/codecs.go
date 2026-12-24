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

// EnumValues binds gqlgen's enum_values mapping. Both directions deliberately
// use a plain map lookup, including the zero value for an unknown key.
func EnumValues[T comparable](
	name string,
	marshal func(string) graphql.Marshaler,
	unmarshal func(any) (string, error),
	values map[string]T,
) Binding {
	return func(b *builder) {
		def := b.e.Schema().Types[name]
		if def == nil || def.Kind != ast.Enum {
			panic("runtime: expected enum " + name)
		}
		names := make(map[T]string, len(values))
		// As in the generated map literal, the last variable in SDL order wins.
		for _, v := range def.EnumValues {
			names[values[v.Name]] = v.Name
		}
		ScalarFunc(name,
			func(v T) graphql.Marshaler { return marshal(names[v]) },
			func(v any) (T, error) {
				key, err := unmarshal(v)
				return values[key], err
			},
		)(b)
	}
}

// ScalarVariant registers an additional Go type selected by field signature.
func ScalarVariant[T any](
	name string,
	m func(T) graphql.Marshaler,
	u func(any) (T, error),
) Binding {
	return func(b *builder) {
		a := b.autoBindings()
		if a.variants == nil {
			a.variants = make(map[string]map[reflect.Type]*scalarCodecs)
		}
		if a.variants[name] == nil {
			a.variants[name] = make(map[reflect.Type]*scalarCodecs)
		}
		codec := tableimpl.NewScalar[*execution](name, m, u)
		a.variants[name][reflect.TypeFor[T]()] = codecsOf(&codec)
	}
}

// ScalarFunc registers a scalar or enum with explicit marshaling and decoding
// functions. Int also accepts int32 and int64, and ID a named string type.
func ScalarFunc[T any](
	name string,
	marshal func(T) graphql.Marshaler,
	unmarshal func(any) (T, error),
) Binding {
	return scalarBinding(
		name,
		tableimpl.NewScalar[*execution](name, marshal, unmarshal),
		marshal != nil && unmarshal != nil,
	)
}

// PointerScalar binds a custom scalar whose codec takes and returns pointers.
func PointerScalar[T any](
	name string,
	m func(*T) graphql.Marshaler,
	u func(any) (*T, error),
) Binding {
	codec := tableimpl.NewScalar[*execution](
		name,
		func(v T) graphql.Marshaler { return m(&v) },
		func(v any) (T, error) {
			p, err := u(v)
			if p == nil {
				var zero T
				if err == nil {
					err = fmt.Errorf("%s decoder returned nil", name)
				}
				return zero, err
			}
			return *p, err
		},
	)
	marshal := func(typ string) tableimpl.Marshal[*execution, *T] {
		write := tableimpl.MarshalFunc[*execution](typ, m)
		return func(ctx context.Context, ec *execution, sel ast.SelectionSet, p *T) graphql.Marshaler {
			if p == nil {
				if typ != name {
					graphql.AddInvalidNullError(ctx, typ)
				}
				return graphql.Null
			}
			return write(ctx, ec, sel, p)
		}
	}
	codec.NonNullPtr = tableimpl.OutOf(marshal(name + "!"))
	codec.NullablePtr = tableimpl.OutOf(marshal(name))
	codec.InNonNullPtr = tableimpl.InOf(tableimpl.UnmarshalFunc[*execution](u))
	codec.InPtr = tableimpl.InOf(tableimpl.UnmarshalFunc[*execution](func(v any) (*T, error) {
		if v == nil {
			return nil, nil
		}
		return u(v)
	}))
	return scalarBinding(name, codec, m != nil && u != nil)
}

func scalarBinding[T any](name string, codec tableimpl.Scalar[*execution, T], valid bool) Binding {
	return func(b *builder) {
		def := b.e.Schema().Types[name]
		t := reflect.TypeFor[T]()
		if def == nil || !def.IsLeafType() || !valid ||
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
		replaced := (name == "Int" && (t == reflect.TypeFor[int64]() || t == reflect.TypeFor[int32]())) ||
			(name == "ID" && t != reflect.TypeFor[string]() && (t.Kind() == reflect.String || t.Kind() == reflect.Int))
		if def.BuiltIn && scalarTypes[name] != nil && !replaced {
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

// MapObject binds a string-keyed Go map to an object with scalar fields.
func MapObject[M ~map[string]any](name string) Binding {
	return func(b *builder) {
		def := b.e.Schema().Types[name]
		if def == nil || def.Kind != ast.Object {
			panic("runtime: invalid map object " + name)
		}
		var obj tableimpl.Object[*execution]
		fields := make([]tableimpl.Field[*execution], len(def.Fields))
		types := make([]reflect.Type, len(fields))
		for i, f := range def.Fields {
			fields[i] = tableimpl.Field[*execution]{Name: f.Name, Case: i + 1}
			if g, _ := directives.ParseGoField(f.Directives.ForName("goField")); g.Batch {
				panic("runtime: MapObject cannot batch " + name + "." + f.Name)
			}
			if scalarTypes[f.Type.Name()] == nil || f.Type.Elem != nil {
				panic("runtime: expected built-in scalar " + name + "." + f.Name)
			}
			types[i] = b.goType(f.Type, false)
		}
		read := func(_ context.Context, _ *execution, o any, i int, _ map[string]any) (any, error) {
			f, t := def.Fields[i-1], types[i-1]
			v := o.(map[string]any)[f.Name]
			if v == nil {
				if t.Kind() == reflect.Pointer {
					return reflect.Zero(t).Interface(), nil
				}
				return nil, nil
			}
			if reflect.TypeOf(v) == t {
				return v, nil
			}
			if t.Kind() == reflect.Pointer && reflect.TypeOf(v) == t.Elem() {
				ptr := reflect.New(t.Elem())
				ptr.Elem().Set(reflect.ValueOf(v))
				return ptr.Interface(), nil
			}
			return nil, fmt.Errorf("unexpected type %T for field %s", v, f.Name)
		}
		obj.InitSparse(b.e.tables, name, read, nil, fields)
		b.scalars[name] = reflect.TypeFor[M]()
		out := tableimpl.OutOf(
			func(ctx context.Context, ec *execution, sel ast.SelectionSet, v M) graphql.Marshaler {
				if v == nil {
					return graphql.Null
				}
				return obj.Marshal(ctx, ec, sel, map[string]any(v))
			},
		)
		b.e.tables.RegisterOut(name, out.Out)
		b.e.tables.RegisterOut(name+"!", out.Out)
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
		root := &b.e.query
		schema := b.e.Schema()
		target := schema.Types[schema.Types[parent].Fields.ForName(name).Type.NamedType]
		if target != nil && target == schema.Mutation {
			root = &b.e.mutation
		}
		marshal := func(ctx context.Context, ec *execution, sel ast.SelectionSet, _ T) graphql.Marshaler {
			return root.Marshal(ctx, ec, sel, nil)
		}
		if target != nil && target == schema.Subscription {
			marshal = func(ctx context.Context, ec *execution, sel ast.SelectionSet, _ T) graphql.Marshaler {
				return b.e.subscription.Subscribe(ctx, ec, sel)(ctx)
			}
		}
		b.fields[parent] = append(b.fields[parent], tableimpl.Field[*execution]{
			Name:       name,
			IsResolver: batch,
			Resolve:    func(context.Context, *execution, any, int, map[string]any) (any, error) { return *new(T), nil },
			Out:        tableimpl.OutOf(marshal).Out,
		})
	}
}
