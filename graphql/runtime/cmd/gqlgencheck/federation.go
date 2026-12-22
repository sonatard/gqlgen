package main

import (
	"go/ast"
	"go/types"
	"strings"

	gql "github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/tools/go/analysis"

	"github.com/99designs/gqlgen/graphql/runtime/internal/subgraph"
)

// Keep the instantiated argument type alongside each literal field set.
// The Go compiler checks that all lookups return the same entity model.
type entityKey struct {
	fields string
	args   types.Type
	nilFn  bool
}

func describeEntity(info *types.Info, call *ast.CallExpr, r registration) (registration, bool) {
	params := info.TypeOf(call.Fun).(*types.Signature).Params()
	if r.kind == "EntityKeys" {
		if call.Ellipsis.IsValid() {
			return r, false
		}
		lookup := params.At(1).Type().(*types.Slice).Elem().(*types.Named)
		r.typ = lookup.TypeArgs().At(0)
		for _, arg := range call.Args[1:] {
			key, ok := ast.Unparen(arg).(*ast.CallExpr)
			if !ok || callee(info, key) != "Key" || len(key.Args) != 2 {
				return r, false
			}
			fields, ok := literal(info, key.Args[0])
			if !ok {
				return r, false
			}
			fn := info.TypeOf(key.Fun).(*types.Signature).Params().At(1).Type().(*types.Signature)
			r.keys = append(r.keys, entityKey{fields, fn.Params().At(1).Type(), info.Types[key.Args[1]].IsNil()})
		}
		return r, true
	}
	if len(call.Args) != 2 {
		return r, false
	}
	fn := params.At(1).Type().(*types.Signature)
	result := fn.Results().At(0).Type()
	r.nilFn = info.Types[call.Args[1]].IsNil()
	switch r.kind {
	case "EntityBatch":
		r.typ = result.(*types.Slice).Elem().(*types.Pointer).Elem()
		r.keys = []entityKey{{args: fn.Params().At(1).Type().(*types.Slice).Elem().(*types.Pointer).Elem()}}
	case "InterfaceEntity":
		r.typ = result
	default:
		r.typ = result.(*types.Pointer).Elem()
	}
	return r, true
}

func checkEntity(pass *analysis.Pass, s *gql.Schema, r registration, federated bool) bool {
	def := s.Types[r.name]
	invalid := func(message string) bool { pass.Reportf(r.at, "%s", message); return false }
	if r.nilFn && r.kind == "EntityBatch" {
		return invalid("invalid batch entity " + r.name)
	}
	if r.nilFn && r.kind == "InterfaceEntity" {
		return invalid("invalid interface entity " + r.name)
	}
	if !federated || r.nilFn {
		return invalid("invalid entity " + r.name)
	}
	switch r.kind {
	case "Entity":
		if _, err := subgraph.EntityKey(def, r.name); err != nil {
			return invalid(err.Error())
		}
	case "InterfaceEntity":
		if _, err := subgraph.InterfaceKey(def, r.name); err != nil {
			return invalid(err.Error())
		}
	case "EntityBatch":
		if len(subgraph.ResolvableKeys(def)) == 0 || def.Kind != gql.Object {
			return invalid("invalid batch entity " + r.name)
		}
		t := r.keys[0].args
		if generic(t) {
			return true
		}
		st, ok := t.Underlying().(*types.Struct)
		if !ok {
			return invalid("invalid batch entity " + r.name)
		}
		fields := make(map[string]bool, st.NumFields())
		for i := range st.NumFields() {
			sf := st.Field(i)
			f := subgraph.BatchField(def, sf.Name())
			if !sf.Exported() || f == nil || fields[f.Name] || !types.Identical(sf.Type(), builtinScalar(f.Type.Name())) {
				return invalid("invalid representation " + r.name + "." + sf.Name())
			}
			fields[f.Name] = true
		}
		if err := subgraph.BatchKey(s, def, fields); err != nil {
			return invalid(err.Error())
		}
	case "EntityKeys":
		selections := make([]string, len(r.keys))
		for i, k := range r.keys {
			selections[i] = k.fields
		}
		matches, err := subgraph.MatchKeys(s, r.name, selections)
		if err != nil {
			return invalid(err.Error())
		}
		for _, m := range matches {
			k := r.keys[m.Index]
			if k.nilFn {
				return invalid("invalid key arguments for " + k.fields)
			}
			if generic(k.args) {
				continue
			}
			st, ok := k.args.Underlying().(*types.Struct)
			if !ok || st.NumFields() != len(m.Fields) {
				return invalid("invalid key arguments for " + k.fields)
			}
			used := map[int]bool{}
			for _, part := range m.Fields {
				name := strings.Join(part.Path, "")
				slot := -1
				for i := range st.NumFields() {
					f := st.Field(i)
					if f.Exported() && strings.EqualFold(f.Name(), name) {
						if slot >= 0 {
							return invalid("ambiguous key field " + name)
						}
						slot = i
					}
				}
				if slot < 0 || used[slot] || !types.Identical(st.Field(slot).Type(), builtinScalar(part.Type)) {
					return invalid("incompatible key field " + strings.Join(part.Path, "."))
				}
				used[slot] = true
			}
		}
	}
	if r.kind == "Entity" || r.kind == "EntityKeys" {
		if _, err := subgraph.Requirements(s, def); err != nil {
			return invalid(err.Error())
		}
	}
	return true
}
