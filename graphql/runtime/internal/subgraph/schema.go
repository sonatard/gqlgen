// Package subgraph builds the same federation document for the linker and checker.
package subgraph

import (
	"errors"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
)

const federationKey = `
scalar _FieldSet
directive @external on FIELD_DEFINITION
directive @requires(fields: _FieldSet!) on FIELD_DEFINITION
directive @link(import: [String!], url: String!) repeatable on SCHEMA
directive @key(fields: _FieldSet!, resolvable: Boolean = true) repeatable on OBJECT | INTERFACE
directive @computedRequires on FIELD_DEFINITION
`

// Load merges the router fields and returns the sorted resolvable objects.
func Load(sources ...*ast.Source) (*ast.Schema, []string, error) {
	key := &ast.Source{Input: federationKey, BuiltIn: true}
	// Collect keys from definitions and extensions before validation so we
	// can merge the router fields without parsing the application SDL twice.
	doc, err := parser.ParseSchemas(
		slices.Concat([]*ast.Source{validator.Prelude}, sources, []*ast.Source{key})...)
	if err != nil {
		return nil, nil, err
	}
	if err := normalizeFederationImports(doc); err != nil {
		return nil, nil, err
	}
	var names []string
	hasQuery := false
	for _, defs := range []ast.DefinitionList{doc.Definitions, doc.Extensions} {
		for _, def := range defs {
			if def.Kind != ast.Object {
				continue
			}
			if def.Name == "Query" {
				hasQuery = true
			}
			if len(ResolvableKeys(def)) > 0 {
				names = append(names, def.Name)
			}
		}
	}
	if !hasQuery {
		return nil, nil, errors.New("runtime: federation requires Query")
	}
	slices.Sort(names)
	names = slices.Compact(names)
	extra := &ast.Source{BuiltIn: true, Input: `
type _Service { sdl: String }
extend type Query { _service: _Service! }
`}
	if len(names) > 0 {
		extra.Input += `
scalar _RequiresMap
directive @populateFromRepresentations on ARGUMENT_DEFINITION
scalar _Any
extend type Query { _entities(representations: [_Any!]!): [_Entity]! }
union _Entity = ` + strings.Join(names, " | ")
	}
	router, err := parser.ParseSchema(extra)
	if err != nil {
		return nil, nil, err
	}
	doc.Merge(router)
	schema, err := validator.ValidateSchemaDocument(doc)
	if err != nil {
		return nil, nil, err
	}
	if schema.Query == nil || schema.Query.Name != "Query" {
		return nil, nil, errors.New("runtime: federation requires Query")
	}
	for _, def := range schema.Types {
		if def.Directives.ForName("key") == nil {
			continue
		}
		for _, d := range def.Directives {
			if d.Name != "key" && d.Name != "entityResolver" {
				return nil, nil, errors.New("runtime: unsupported entity directive @" + d.Name)
			}
		}
	}
	return schema, names, nil
}

// ResolvableKeys excludes keys that only describe references.
func ResolvableKeys(def *ast.Definition) ast.DirectiveList {
	var keys ast.DirectiveList
	if def == nil {
		return nil
	}
	for _, d := range def.Directives {
		if d.Name != "key" {
			continue
		}
		if arg := d.Arguments.ForName("resolvable"); arg == nil || arg.Value.Raw != "false" {
			keys = append(keys, d)
		}
	}
	return keys
}

// EntityKey checks the single string key accepted by runtime.Entity.
func EntityKey(def *ast.Definition, name string) (*ast.FieldDefinition, error) {
	keys := ResolvableKeys(def)
	if len(keys) != 1 || def.Kind != ast.Object {
		return nil, errors.New("invalid entity " + name)
	}
	key := strings.TrimSpace(keys[0].Arguments.ForName("fields").Value.Raw)
	field := def.Fields.ForName(key)
	if field == nil || (field.Type.String() != "ID!" && field.Type.String() != "String!") {
		return nil, errors.New("unsupported key for " + name)
	}
	return field, nil
}
