package runtime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

type entityResolver func(context.Context, map[string]any) (any, error)
type service struct{ SDL *string }

const federationKey = `
scalar _FieldSet
directive @external on FIELD_DEFINITION
directive @requires(fields: _FieldSet!) on FIELD_DEFINITION
directive @link(import: [String!], url: String!) repeatable on SCHEMA
directive @key(fields: _FieldSet!, resolvable: Boolean = true) repeatable on OBJECT
`

// MustNewFederatedSchema adds service and entity queries. The SDL must define
// Query. Federation 2 schemas can import @key through @link.
func MustNewFederatedSchema(sdl string, bindings ...Binding) graphql.ExecutableSchema {
	source := &ast.Source{Input: sdl}
	key := &ast.Source{Input: federationKey, BuiltIn: true}
	schema := gqlparser.MustLoadSchema(source, key)
	if schema.Query == nil || schema.Query.Name != "Query" {
		panic("runtime: federation requires Query")
	}
	var names []string
	for name, def := range schema.Types {
		if def.Directives.ForName("key") != nil {
			for _, d := range def.Directives {
				if d.Name != "key" {
					panic("runtime: unsupported entity directive @" + d.Name)
				}
				if arg := d.Arguments.ForName("resolvable"); arg != nil && arg.Value.Raw != "true" {
					panic("runtime: non-resolvable key on " + name)
				}
			}
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		panic("runtime: federation requires an entity")
	}
	slices.Sort(names)
	extra := &ast.Source{BuiltIn: true, Input: `
scalar _Any
type _Service { sdl: String }
extend type Query {
 _service: _Service!
 _entities(representations: [_Any!]!): [_Entity]!
}
union _Entity = ` + strings.Join(names, " | ")}
	schema = gqlparser.MustLoadSchema(source, key, extra)
	setup := func(b *builder) {
		entities := make(map[string]entityResolver, len(names))
		b.entities = entities
		Object[service]("_Service")(b)
		Union[any]("_Entity")(b)
		b.e.tables.RegisterIn("[_Any!]!", tableimpl.ListIn(false, tableimpl.UnmarshalFunc[*execution](graphql.UnmarshalMap)))
		b.fields["Query"] = []tableimpl.Field[*execution]{
			{Name: "_service", Resolve: func(_ context.Context, ec *execution, _ any, _ int, _ map[string]any) (any, error) {
				if ec.DisableIntrospection {
					return nil, errors.New("federated introspection disabled")
				}
				return &service{SDL: &sdl}, nil
			}},
			{Name: "_entities", Resolve: func(ctx context.Context, ec *execution, _ any, _ int, args map[string]any) (any, error) {
				return resolveEntities(ctx, ec, entities, args["representations"].([]map[string]any)), nil
			}},
		}
	}
	return linkSchema(schema, append([]Binding{setup}, bindings...))
}

// Entity registers the object model and lookup function for one @key type.
func Entity[T any](name string, lookup func(context.Context, string) (*T, error)) Binding {
	return func(b *builder) {
		def := b.e.Schema().Types[name]
		if b.entities == nil || lookup == nil || def == nil || len(def.Directives) != 1 || def.Directives[0].Name != "key" {
			panic("runtime: invalid entity " + name)
		}
		key := strings.TrimSpace(def.Directives[0].Arguments.ForName("fields").Value.Raw)
		field := def.Fields.ForName(key)
		if field == nil || (field.Type.String() != "ID!" && field.Type.String() != "String!") {
			panic("runtime: unsupported key for " + name)
		}
		decode := graphql.UnmarshalID
		if field.Type.Name() == "String" {
			decode = graphql.UnmarshalString
		}
		registerEntity[T](b, def, func(ctx context.Context, rep map[string]any) (any, error) {
			if raw, ok := rep[key]; !ok || raw == nil {
				reason := "all null value KeyFields"
				if !ok {
					reason = fmt.Sprintf("missing Key Field %q", key)
				}
				return nil, fmt.Errorf("finding resolver for Entity %q: type not found for %s due to type not found due to %s for %s", name, name, reason, name)
			}
			value, err := decode(rep[key])
			if err != nil {
				return nil, err
			}
			result, err := lookup(ctx, value)
			if err != nil {
				return nil, fmt.Errorf("resolving Entity %q: %w", name, err)
			}
			return result, nil
		})
	}
}

func resolveEntities(ctx context.Context, ec *execution, entities map[string]entityResolver, reps []map[string]any) []any {
	out := make([]any, len(reps))
	var group sync.WaitGroup
	for i, rep := range reps {
		name, ok := rep["__typename"].(string)
		if !ok {
			ec.Error(ctx, errors.New("__typename must be an existing string"))
			continue
		}
		resolve := entities[name]
		if resolve == nil {
			ec.Error(ctx, fmt.Errorf("unknown type: %s", name))
			continue
		}
		group.Go(func() {
			defer func() {
				if v := recover(); v != nil {
					ec.Error(ctx, ec.Recover(ctx, v))
				}
			}()
			value, err := resolve(ctx, rep)
			if err != nil {
				ec.Error(ctx, err)
				return
			}
			out[i] = value
		})
	}
	group.Wait()
	return out
}
