package main

import (
	"go/types"
	"slices"
	"strings"

	gql "github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/tools/go/analysis"

	"github.com/99designs/gqlgen/graphql/runtime/internal/directives"
)

// checkInferredFields follows resolver signatures without executing the factories.
// The remaining checks require a complete static binding list.
func checkInferredFields(
	pass *analysis.Pass,
	s *gql.Schema,
	root registration,
	list []registration,
) {
	skipped := map[string]bool{}
	models := map[string]types.Type{}
	for _, r := range list {
		switch r.kind {
		case "SkipDirective":
			skipped[r.name] = true
		case "Object", "Input", "Scalar", "Enum", "ScalarFunc":
			models[r.name] = r.typ
		}
	}
	for _, def := range []*gql.Definition{s.Query, s.Mutation, s.Subscription} {
		if def == nil {
			continue
		}
		for _, d := range def.Directives {
			pos := s.Directives[d.Name].Position
			if skipped[d.Name] || slices.Contains(directives.Generator, d.Name) ||
				directives.Linked(d.Name) ||
				(pos != nil && pos.Src != nil && pos.Src.BuiltIn) {
				continue
			}
			pass.Reportf(
				root.at,
				"Resolvers does not execute @%s on root type %s; apply it to fields for execution",
				d.Name,
				def.Name,
			)
		}
	}
	var visit func(string, types.Type)
	seen := map[string]bool{}
	visit = func(name string, t types.Type) {
		def := s.Types[name]
		if def == nil || seen[name] || (def.Kind != gql.Object && def.Kind != gql.InputObject) {
			return
		}
		if explicit := models[name]; explicit != nil {
			t = explicit
		}
		for {
			t = withoutPointer(t)
			slice, ok := t.Underlying().(*types.Slice)
			if !ok {
				break
			}
			t = slice.Elem()
		}
		st, ok := t.Underlying().(*types.Struct)
		if !ok {
			return
		}
		seen[name] = true
		for _, f := range def.Fields {
			g, _ := directives.ParseGoField(f.Directives.ForName("goField"))
			if g.Batch || g.ForceResolver {
				continue
			}
			key := name + "." + f.Name
			slot := fieldMapping{}.find(st, key, f)
			if slot < 0 {
				continue
			}
			field := st.Field(slot)
			if g.Type != "" &&
				!validFieldType(
					field.Type(),
					f.Type,
					g.Type,
					def.Kind == gql.InputObject,
					models[f.Type.Name()],
				) {
				pass.Reportf(
					root.at,
					"incompatible @goField type %s on %s%s",
					g.Type,
					key,
					schemaLocation(f),
				)
			}
			visit(f.Type.Name(), field.Type())
		}
	}
	factories := types.NewMethodSet(root.typ)
	for factory := range factories.Methods() {
		def := s.Types[factory.Obj().Name()]
		sig := factory.Type().(*types.Signature)
		if def == nil || sig.Results().Len() != 1 {
			continue
		}
		methods := types.NewMethodSet(sig.Results().At(0).Type())
		for m := range methods.Methods() {
			fn := m.Type().(*types.Signature)
			for _, f := range def.Fields {
				if !strings.EqualFold(f.Name, m.Obj().Name()) || fn.Results().Len() == 0 {
					continue
				}
				visit(f.Type.Name(), fn.Results().At(0).Type())
				offset := fn.Params().Len() - len(f.Arguments)
				if offset > 1 {
					visit(def.Name, fn.Params().At(1).Type())
				}
				if offset >= 0 {
					for k, a := range f.Arguments {
						visit(a.Type.Name(), fn.Params().At(offset+k).Type())
					}
				}
			}
		}
	}
}
