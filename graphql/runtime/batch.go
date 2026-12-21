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
	return func(b *builder) {
		b.pending = append(b.pending, func(b *builder) {
			key := parent + "." + name
			if _, ok := b.objects[parent].(**P); !ok || fn == nil {
				panic("runtime: invalid batch parent " + key)
			}
			def := b.e.Schema().Types[parent]
			if def == nil || def.Kind != ast.Object {
				panic("runtime: invalid batch parent " + key)
			}
			f := def.Fields.ForName(name)
			if f == nil || len(f.Arguments) != 0 || b.goType(f.Type, false) != reflect.TypeFor[R]() {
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
					list := tableimpl.MarshalList(elem, tableimpl.ListOptions{Nullable: nullable, ElemNonNull: true})
					out := tableimpl.OutOf(func(ctx context.Context, ec *execution, sel ast.SelectionSet, v []*P) graphql.Marshaler {
						return list(graphql.WithBatchParents(ctx, parent, v, nil), ec, sel, v)
					})
					s.RegisterOut(typ, out.Out)
				}
			}
			b.fields[parent] = append(b.fields[parent], tableimpl.Field[*execution]{
				Name: name, IsResolver: true,
				ResolveBatch: func(ctx context.Context, _ *execution, obj any, field graphql.CollectedField) (any, error) {
					if group, ok := graphql.BatchParentsFor[*P](ctx, parent); ok {
						result := group.FieldResult(field, func() (any, error) { return fn(ctx, group.Parents) })
						return graphql.ResolveBatchGroupResult[R](ctx, group.Index, len(group.Parents), result, key, group.IndexMap)
					}
					results, err := fn(ctx, []*P{obj.(*P)})
					return graphql.ResolveBatchSingleResult(ctx, results, err, key)
				},
			})
		})
	}
}
