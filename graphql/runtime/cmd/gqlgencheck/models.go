package main

import (
	"fmt"
	"go/types"
	"strings"

	gql "github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/tools/go/analysis"
)

// The map input binding stores every declared field under its GraphQL name.
func mapInput(t types.Type) bool {
	return types.Identical(t, types.NewMap(types.Typ[types.String], types.Universe.Lookup("any").Type()))
}

func checkModel(pass *analysis.Pass, s *gql.Schema, models map[string]types.Type, reg registration, overrides map[string]string, complete bool) {
	def := s.Types[reg.name]
	input := reg.kind == "Input"
	kind := gql.Object
	if input {
		kind = gql.InputObject
	}
	at := reg.at
	if def == nil || def.Kind != kind {
		pass.Reportf(at, "%s registration %q does not match a GraphQL %s", reg.kind, reg.name, kind)
		return
	}
	t := models[reg.name]
	if generic(t) || (input && mapInput(t)) {
		return
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		pass.Reportf(at, "%s must be registered with a Go struct", reg.name)
		return
	}
	fields := map[string]*types.Var{}
	for i := range st.NumFields() {
		field := st.Field(i)
		if !field.Exported() {
			continue
		}
		key := strings.ToLower(field.Name())
		if _, ok := fields[key]; ok {
			fields[key] = nil
		} else {
			fields[key] = field
		}
	}
	for _, f := range def.Fields {
		key := reg.name + "." + f.Name
		override := overrides[key]
		if input && override == "InputField" {
			continue
		}
		if !input && (!complete || (override != "" && override != "StoredField")) {
			continue
		}
		if !input && override == "" && len(f.Arguments) > 0 {
			pass.Reportf(at, "missing resolver for %s%s", key, schemaLocation(f))
			continue
		}
		field, found := fields[strings.ToLower(f.Name)]
		if !found {
			pass.Reportf(at, "%s has no matching exported Go field%s", key, schemaLocation(f))
			continue
		}
		if field == nil {
			pass.Reportf(at, "%s matches multiple exported Go fields", key)
			continue
		}
		pos := at
		if field.Pkg() == pass.Pkg && field.Pos().IsValid() {
			pos = field.Pos()
		}
		got := field.Type()
		if complete && !s.Types[f.Type.Name()].BuiltIn && models[f.Type.Name()] == nil {
			pass.Reportf(pos, "%s refers to unregistered GraphQL type %s", key, f.Type.Name())
			continue
		}
		if input && !f.Type.NonNull && f.Type.Elem == nil && s.Types[f.Type.Name()].BuiltIn {
			if n, ok := types.Unalias(got).(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "github.com/99designs/gqlgen/graphql" && n.Obj().Name() == "Omittable" {
				got = n.TypeArgs().At(0)
			}
		}
		checkType(pass, pos, key, s, models, f.Type, got)
	}
}

func schemaLocation(f *gql.FieldDefinition) string {
	if p := f.Position; p != nil && p.Src != nil && p.Src.Name != "" {
		return fmt.Sprintf(" (%s:%d)", p.Src.Name, p.Line)
	}
	return ""
}
