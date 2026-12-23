package runtime

import (
	"context"
	"reflect"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

// ValueObject binds non-null occurrences of an object to T, including list elements.
func ValueObject[T any](name string) Binding {
	return func(b *builder) {
		Object[T](name)(b)
		if b.values == nil {
			b.values = make(
				map[string]func(*tableimpl.Schema[*execution], *tableimpl.Object[*execution], bool),
			)
		}
		b.values[name] = func(s *tableimpl.Schema[*execution], o *tableimpl.Object[*execution], batch bool) {
			elem := tableimpl.MarshalObject[*execution, T](o)
			s.RegisterOut(name+"!", tableimpl.OutOf(elem).Out)
			for _, nullable := range []bool{true, false} {
				key := "[" + name + "!]"
				if !nullable {
					key += "!"
				}
				list := tableimpl.MarshalList(elem, objectList(s, nullable))
				out := tableimpl.OutOf(
					func(ctx context.Context, ec *execution, sel ast.SelectionSet, v []T) graphql.Marshaler {
						if batch {
							parents := make([]*T, len(v))
							for i := range v {
								parents[i] = &v[i]
							}
							ctx = graphql.WithBatchParents(ctx, name, parents, nil)
						}
						return list(ctx, ec, sel, v)
					},
				)
				s.RegisterOut(key, out.Out)
			}
		}
	}
}

// Resolver binds a model field with an argument struct, like Query.
func Resolver[P, A, R any](
	parent, name string,
	fn func(context.Context, *P, A) (R, error),
) Binding {
	return modelResolver(parent, name, fn, false, false)
}

// ModelMethod binds a method in Go argument order. Set concurrent for methods
// that take a context and can run concurrently with sibling fields.
func ModelMethod[P, A, R any](
	parent, name string,
	concurrent bool,
	fn func(context.Context, *P, A) (R, error),
) Binding {
	return modelResolver(parent, name, fn, true, concurrent)
}

func modelResolver[P, A, R any](
	parent, name string,
	fn func(context.Context, *P, A) (R, error),
	method, concurrent bool,
) Binding {
	return func(b *builder) {
		b.deferField(func(b *builder, names map[string]bool) {
			if names != nil {
				names[parent+"."+name] = true
				return
			}
			def := b.e.Schema().Types[parent]
			key := parent + "." + name
			if _, ok := b.objects[parent].(**P); !ok || def == nil || fn == nil {
				panic("runtime: invalid resolver " + key)
			}
			f := def.Fields.ForName(name)
			t := reflect.TypeFor[A]()
			if f == nil || t.Kind() != reflect.Struct || len(f.Arguments) != t.NumField() {
				panic("runtime: incompatible resolver " + key)
			}
			typ, ok := b.result(f, reflect.TypeFor[R]())
			if !ok {
				panic("runtime: incompatible result " + key)
			}
			slots := make([]string, t.NumField())
			args := make([]tableimpl.Arg[*execution], t.NumField())
			for _, arg := range f.Arguments {
				i := fieldIndex(t, arg.Name)
				if slots[i] != "" {
					panic("runtime: duplicate argument " + key)
				}
				switch typ := t.Field(i).Type; {
				case typ == b.goType(arg.Type, true):
					args[i] = b.e.tables.DefaultArg(arg)
				case method && arg.DefaultValue != nil && b.scalars[arg.Type.Name()] == typ:
					args[i] = tableimpl.Arg[*execution]{
						Name: arg.Name,
						Type: reflect.Zero(reflect.PointerTo(typ)).Interface(),
					}
				default:
					panic("runtime: incompatible argument " + key + "." + arg.Name)
				}
				slots[i] = arg.Name
			}
			for _, old := range b.fields[parent] {
				if old.Name == name {
					panic("runtime: duplicate resolver " + key)
				}
			}
			decoder := newArgumentDecoder(t, slots)
			b.fields[parent] = append(
				b.fields[parent],
				tableimpl.Field[*execution]{
					Name:       name,
					Type:       typ,
					IsMethod:   method,
					Concurrent: concurrent,
					IsResolver: !method,
					Args:       args,
					Resolve: func(ctx context.Context, _ *execution, obj any, _ int, args map[string]any) (any, error) {
						return fn(ctx, obj.(*P), decodeArguments[A](decoder, args))
					},
				},
			)
		})
	}
}

// OptionalString binds a method that distinguishes absent and empty strings.
func OptionalString[P any](parent, name string, fn func(*P) (string, bool)) Binding {
	return func(b *builder) {
		b.deferField(func(b *builder, names map[string]bool) {
			if names != nil {
				names[parent+"."+name] = true
				return
			}
			def := b.e.Schema().Types[parent]
			if _, ok := b.objects[parent].(**P); !ok || fn == nil || def == nil ||
				def.Fields.ForName(name) == nil ||
				def.Fields.ForName(name).Type.String() != "String" ||
				len(def.Fields.ForName(name).Arguments) != 0 {
				panic("runtime: invalid optional method " + parent + "." + name)
			}
			b.fields[parent] = append(
				b.fields[parent],
				tableimpl.Field[*execution]{
					Name:     name,
					IsMethod: true,
					Out:      b.e.tables.Scalars.String.Nullable.Out,
					Resolve: func(_ context.Context, _ *execution, obj any, _ int, _ map[string]any) (any, error) {
						v, ok := fn(obj.(*P))
						if !ok {
							return nil, nil
						}
						return v, nil
					},
				},
			)
		})
	}
}

// Matrix binds a non-null list of non-null lists of scalar values.
func Matrix[T any](name string, m func(T) graphql.Marshaler) Binding {
	return func(b *builder) {
		// Both levels contain only scalar data. Match the generated marshaler
		// and avoid creating a field context and a goroutine per row.
		opts := tableimpl.ListOptions{ElemNonNull: true, Leaf: true}
		row := tableimpl.MarshalList(tableimpl.MarshalFunc[*execution](name+"!", m), opts)
		b.e.tables.RegisterOut("[["+name+"!]!]!", tableimpl.ListOut(row, opts))
	}
}
