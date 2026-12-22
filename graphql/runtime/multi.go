package runtime

import (
	"context"
	"fmt"
	"reflect"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime/internal/subgraph"
	"github.com/99designs/gqlgen/graphql/tableimpl"
	"github.com/99designs/gqlgen/plugin/federation/fedruntime"
)

type multiResolver func(context.Context, *execution, []map[string]any, []int, []any) error

// EntityBatch groups router representations by type. A holds the key and
// preloaded external fields. Per-entity errors use the original list indices.
func EntityBatch[A, T any](name string, fn func(context.Context, []*A) ([]*T, error)) Binding {
	return func(b *builder) {
		def := b.e.Schema().Types[name]
		t := reflect.TypeFor[A]()
		if b.multi == nil || len(resolvableKeys(def)) == 0 || def.Kind != ast.Object || fn == nil ||
			t.Kind() != reflect.Struct {
			panic("runtime: invalid batch entity " + name)
		}
		Object[T](name)(b)
		parts := make([]keyPart, t.NumField())
		fields := make(map[string]bool, len(parts))
		for i := range parts {
			sf := t.Field(i)
			f := subgraph.BatchField(def, sf.Name)
			if !sf.IsExported() || f == nil || fields[f.Name] ||
				scalarTypes[f.Type.Name()] != sf.Type {
				panic("runtime: invalid representation " + name + "." + t.Field(i).Name)
			}
			fields[f.Name] = true
			parts[i] = keyPart{path: []string{f.Name}, slot: i, typ: f.Type.Name()}
		}
		if err := subgraph.BatchKey(b.e.Schema(), def, fields); err != nil {
			panic("runtime: " + err.Error())
		}
		b.multi[name] = func(ctx context.Context, ec *execution, reps []map[string]any, indices []int, out []any) error {
			args := make([]*A, len(indices))
			for i, index := range indices {
				a := new(A)
				for _, p := range parts {
					if err := p.set(
						ctx,
						reflect.ValueOf(a).Elem(),
						reps[index][p.path[0]],
					); err != nil {
						return err
					}
				}
				args[i] = a
			}
			results, err := fn(ctx, args)
			errs, fatal := fedruntime.SplitEntityBatchErrors(err)
			if fatal != nil {
				return fatal
			}
			if len(results) != len(indices) || len(errs) > 0 && len(errs) != len(indices) {
				return fmt.Errorf("invalid batch size for %s", name)
			}
			for i, index := range indices {
				if len(errs) > 0 && errs[i] != nil {
					ec.Error(graphql.WithPathContext(ctx, graphql.NewPathWithIndex(index)), errs[i])
					continue
				}
				if results[i] != nil {
					out[index] = results[i]
				}
			}
			return nil
		}
	}
}

// InterfaceEntity resolves an interface representation by its single ID key.
func InterfaceEntity[I any](name string, fn func(context.Context, string) (I, error)) Binding {
	return func(b *builder) {
		Interface[I](name)(b)
		def := b.e.Schema().Types[name]
		if b.entities == nil || fn == nil {
			panic("runtime: invalid interface entity " + name)
		}
		key, err := subgraph.InterfaceKey(def, name)
		if err != nil {
			panic("runtime: " + err.Error())
		}
		b.entities[name] = func(ctx context.Context, rep map[string]any) (any, error) {
			id, err := graphql.UnmarshalID(rep[key])
			if err != nil {
				return nil, err
			}
			return fn(ctx, id)
		}
	}
}

// Add the internal representation argument after validating application
// signatures. The router supplies it through the parent field context.
func (b *builder) linkComputedRequires() {
	var fields []*ast.FieldDefinition
	for _, def := range b.e.Schema().Types {
		for _, f := range def.Fields {
			if f.Directives.ForName("computedRequires") != nil {
				fields = append(fields, f)
			}
		}
	}
	if len(fields) == 0 {
		return
	}
	s := b.e.tables
	s.ArgumentDirectivesWithNull = true
	b.directives["populateFromRepresentations"] = true
	s.RegisterIn(
		"_RequiresMap",
		tableimpl.InOf(tableimpl.UnmarshalFunc[*execution](graphql.UnmarshalMap)).In,
	)
	var d tableimpl.DirectiveDef[*execution]
	d.Init(
		s,
		"populateFromRepresentations",
		nil,
		func(ctx context.Context, _ *execution, _ any, _ graphql.Resolver, _ []any) (any, error) {
			return graphql.FederationRequires(ctx)
		},
		nil,
	)
	for _, f := range fields {
		f.Arguments = append(
			f.Arguments,
			&ast.ArgumentDefinition{
				Name: "_federationRequires",
				Type: ast.NamedType("_RequiresMap", nil),
				Directives: ast.DirectiveList{
					&ast.Directive{
						Name:       "populateFromRepresentations",
						Definition: b.e.Schema().Directives["populateFromRepresentations"],
					},
				},
			},
		)
	}
}
