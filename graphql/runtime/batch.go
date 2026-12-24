package runtime

import (
	"context"
	"reflect"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

// Batch binds an argument-free field with one result per parent. Lists of
// parents must use non-null elements so the result indices match the list.
func Batch[P, R any](parent, name string, fn func(context.Context, []*P) ([]R, error)) Binding {
	return batchBinding(parent, name, nil, fn)
}

// BatchArg binds a batch resolver with one argument shared by the batch.
func BatchArg[P, A, R any](
	parent, name string,
	fn func(context.Context, []*P, A) ([]R, error),
) Binding {
	if fn == nil {
		panic("runtime: invalid batch resolver " + parent + "." + name)
	}
	return func(b *builder) {
		def := b.e.Schema().Types[parent]
		if def == nil || def.Fields.ForName(name) == nil ||
			len(def.Fields.ForName(name).Arguments) != 1 {
			panic("runtime: expected one batch argument for " + parent + "." + name)
		}
		key := def.Fields.ForName(name).Arguments[0].Name
		batchBinding(
			parent,
			name,
			reflect.TypeFor[A](),
			func(ctx context.Context, objects []*P) ([]R, error) {
				var value A
				if fc := graphql.GetFieldContext(ctx); fc != nil && fc.Args[key] != nil {
					value = fc.Args[key].(A)
				}
				return fn(ctx, objects, value)
			},
		)(
			b,
		)
	}
}

func batchBinding[P, R any](
	parent, name string,
	arg reflect.Type,
	fn func(context.Context, []*P) ([]R, error),
) Binding {
	return func(b *builder) {
		b.deferField(func(b *builder, names map[string]bool) {
			if names != nil {
				names[parent+"."+name] = true
				return
			}
			key := parent + "." + name
			if _, ok := b.objects[parent].(**P); !ok || fn == nil {
				panic("runtime: invalid batch parent " + key)
			}
			def := b.e.Schema().Types[parent]
			if def == nil || def.Kind != ast.Object {
				panic("runtime: invalid batch parent " + key)
			}
			f := def.Fields.ForName(name)
			if f == nil || b.goType(f.Type, false) != reflect.TypeFor[R]() ||
				(arg == nil && len(f.Arguments) > 0) ||
				(arg != nil && b.goType(f.Arguments[0].Type, true) != arg) {
				panic("runtime: invalid batch field " + key)
			}
			for _, prev := range b.fields[parent] {
				if prev.Name == name {
					panic("runtime: duplicate field " + key)
				}
			}
			b.batch[parent] = func(s *tableimpl.Schema[*execution], obj *tableimpl.Object[*execution]) {
				elem := tableimpl.MarshalObjectPtr[*execution, *P](parent+"!", obj)
				for _, nullable := range []bool{false, true} {
					typ := "[" + parent + "!]"
					if !nullable {
						typ += "!"
					}
					list := tableimpl.MarshalList(elem, objectList(s, nullable))
					out := tableimpl.OutOf(
						func(ctx context.Context, ec *execution, sel ast.SelectionSet, v []*P) graphql.Marshaler {
							return list(graphql.WithBatchParents(ctx, parent, v, nil), ec, sel, v)
						},
					)
					s.RegisterOut(typ, out.Out)
					if !nullable {
						s.RegisterOut(
							"["+typ+"]!",
							tableimpl.ListOut(out.Marshal, objectList(s, false)),
						)
					}
				}
			}
			b.fields[parent] = append(b.fields[parent], tableimpl.Field[*execution]{
				Name:       name,
				IsResolver: true,
				ResolveBatch: func(ctx context.Context, _ *execution, obj any, field graphql.CollectedField) (any, error) {
					if group, ok := graphql.BatchParentsFor[*P](ctx, parent); ok {
						result := group.FieldResult(
							field,
							func() (any, error) { return fn(ctx, group.Parents) },
						)
						return graphql.ResolveBatchGroupResult[R](
							ctx,
							group.Index,
							len(group.Parents),
							result,
							key,
							group.IndexMap,
						)
					}
					results, err := fn(ctx, []*P{obj.(*P)})
					return graphql.ResolveBatchSingleResult(ctx, results, err, key)
				},
			})
		})
	}
}

type batchCall func(context.Context, any, map[string]any, map[int]int) (any, error)

func (d *discovery) batchField(
	f *tableimpl.Field[*execution],
	parent string,
	t reflect.Type,
	call batchCall,
) {
	key := parent + "." + f.Name
	d.batch[parent] = func(*tableimpl.Schema[*execution], *tableimpl.Object[*execution]) {}
	f.Resolve = nil
	f.ResolveBatch = func(ctx context.Context, _ *execution, obj any, field graphql.CollectedField) (any, error) {
		run := func(parents any, indices map[int]int) ([]any, error) {
			var args map[string]any
			if fc := graphql.GetFieldContext(ctx); fc != nil {
				args = fc.Args
			}
			out, err := call(ctx, parents, args, indices)
			v := reflect.ValueOf(out)
			values := make([]any, v.Len())
			for i := range values {
				values[i] = v.Index(i).Interface()
			}
			return values, err
		}
		if group := graphql.GetBatchParentGroup(
			ctx,
			parent,
		); group != nil &&
			reflect.TypeOf(group.Parents) == t {
			if index, ok := graphql.BatchParentIndex(ctx); ok {
				alias := field.Alias
				if alias == "" {
					alias = field.Name
				}
				result := group.GetFieldResult(
					alias,
					func() (any, error) { return run(group.Parents, group.IndexMap) },
				)
				return graphql.ResolveBatchGroupResult[any](
					ctx,
					index,
					reflect.ValueOf(group.Parents).Len(),
					result,
					key,
					group.IndexMap,
				)
			}
		}
		// A batch returning an interface slice cannot supply []*P, even if
		// every result happens to have the same concrete type.
		fc := graphql.GetFieldContext(ctx)
		if fc != nil && fc.Parent != nil && fc.Parent.Field.Definition != nil &&
			fc.Parent.Field.Definition.Type.NamedType == parent {
			if group, ok := graphql.BatchParentsFor[any](ctx, parent); ok &&
				reflect.TypeOf(group.Parents[0]) == t.Elem() {
				result := group.FieldResult(field, func() (any, error) {
					parents := reflect.MakeSlice(t, len(group.Parents), len(group.Parents))
					for i, v := range group.Parents {
						parents.Index(i).Set(reflect.ValueOf(v))
					}
					return run(parents.Interface(), group.IndexMap)
				})
				return graphql.ResolveBatchGroupResult[any](
					ctx,
					group.Index,
					len(group.Parents),
					result,
					key,
					group.IndexMap,
				)
			}
		}
		parents := reflect.MakeSlice(t, 1, 1)
		parents.Index(0).Set(reflect.ValueOf(obj))
		values, err := run(parents.Interface(), nil)
		return graphql.ResolveBatchSingleResult(ctx, values, err, key)
	}
}
