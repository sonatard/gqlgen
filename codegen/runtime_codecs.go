package codegen

import (
	"fmt"
	"go/types"
	"maps"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/codegen/config"
)

type runtimeCast struct {
	*config.TypeReference
	Model     types.Type
	Wire      types.Type
	Alternate bool
}

// Strip only SDL list dimensions. A scalar can itself be a slice or map.
func runtimeLeaf(t *config.TypeReference) types.Type {
	g := types.Unalias(t.GO)
	for a := t.GQL; a.Elem != nil; a = a.Elem {
		list, ok := g.(*types.Slice)
		if !ok {
			return nil
		}
		g = types.Unalias(list.Elem())
	}
	if ptr, ok := g.(*types.Pointer); ok {
		g = types.Unalias(ptr.Elem())
	}
	return g
}

func (r *runtimeData) prepareCodecs() []error {
	var problems []error
	primary := map[string]types.Type{}
	seen := map[string]bool{}
	// Lists and Omittable use the primary registration. Resolve ties in
	// sorted reference order, independent of schema map traversal.
	refs := make([]*config.TypeReference, 0, len(r.ReferencedTypes))
	for _, k := range slices.Sorted(maps.Keys(r.ReferencedTypes)) {
		t := r.ReferencedTypes[k]
		if !t.Definition.IsLeafType() || t.HasEnumValues() || t.Marshaler == nil ||
			strings.HasPrefix(t.Definition.Name, "__") {
			continue
		}
		refs = append(refs, t)
	}
	slices.SortStableFunc(refs, func(a, b *config.TypeReference) int {
		if (a.IsSlice() || a.IsOmittable) == (b.IsSlice() || b.IsOmittable) {
			return 0
		}
		if a.IsSlice() || a.IsOmittable {
			return -1
		}
		return 1
	})
	for _, t := range refs {
		name := t.Definition.Name
		model := runtimeLeaf(t)
		if model == nil {
			continue
		}
		if runtimeDefaultFloat(t) {
			continue
		}
		key := name + ":" + model.String()
		if seen[key] {
			continue
		}
		wire := t.Marshaler.Signature().Params().At(0).Type()
		same := types.Identical(model, wire) || model.String() == wire.String()
		if ptr, ok := wire.(*types.Pointer); ok && !t.IsContext && t.Unmarshaler != nil &&
			sameRuntimeType(ptr.Elem(), model) &&
			pointerDecoder(t, wire) &&
			primary[name] == nil &&
			!t.Definition.BuiltIn {
			primary[name] = model
			seen[key] = true
			r.Scalars[name] = t
			continue
		}
		if t.IsContext || t.Unmarshaler == nil || isRuntimePointer(wire) ||
			!same && (!types.ConvertibleTo(model, wire) || !types.ConvertibleTo(wire, model)) {
			problems = append(
				problems,
				fmt.Errorf(
					"exec.mode: runtime requires paired non-context value codecs for %s (%s via %s)",
					name,
					model,
					wire,
				),
			)
			continue
		}
		standard := map[string]string{"ID": "string", "String": "string", "Int": "int", "Float": "float64", "Boolean": "bool"}[name]
		if primary[name] == nil {
			primary[name] = model
			if standard != "" && !runtimeBuiltin(name, standard, model) {
				problems = append(
					problems,
					fmt.Errorf(
						"exec.mode: runtime cannot replace built-in %s with %s",
						name,
						model,
					),
				)
				continue
			}
		}
		seen[key] = true
		alternate := !sameRuntimeType(primary[name], model)
		if alternate || t.CastType != nil || !same {
			if same {
				wire = nil
			}
			r.Casts = append(r.Casts, runtimeCast{t, model, wire, alternate})
		} else if standard == "" || model.String() != standard || t.Marshaler.Pkg().Path() != "github.com/99designs/gqlgen/graphql" {
			r.Scalars[name] = t
		}
	}
	models := map[string]types.Type{}
	for _, o := range slices.Concat(r.Objects, r.Inputs) {
		models[o.Name] = o.Type
	}
	for name, i := range r.Interfaces {
		models[name] = i.Type
	}
	check := func(path string, t *config.TypeReference, input bool) {
		if t == nil || t.Definition == nil {
			return
		}
		name := t.Definition.Name
		fail := func(why string) {
			problems = append(
				problems,
				fmt.Errorf("exec.mode: runtime: %s: %s (%s): %s", path, name, t.GO, why),
			)
		}
		if !t.Definition.IsLeafType() {
			if t.IsRoot {
				return
			}
			got := runtimeLeaf(t)
			want := models[name]
			switch {
			case want == nil || got == nil:
				fail("missing model binding or unsupported list shape")
			case t.Definition.IsAbstractType():
				if _, ok := got.Underlying().(*types.Interface); !ok {
					fail("expected interface or union model")
				}
			case !sameRuntimeType(got, want):
				_, isMap := want.Underlying().(*types.Map)
				if !isMap || !types.AssignableTo(got, want) {
					fail("incompatible model; expected " + want.String())
				}
			}
			return
		}
		if t.HasEnumValues() {
			if r.Enums[name] == nil {
				fail("missing enum mapping")
			}
			return
		}
		if runtimeDefaultFloat(t) {
			return
		}
		if t.IsContext {
			if input && t.Marshaler == nil && t.GQL.Elem == nil && t.Definition.BuiltIn {
				return
			}
			fail("context codecs are unsupported")
			return
		}
		if t.IsMarshaler {
			return
		}
		model := runtimeLeaf(t)
		if model == nil {
			fail("unsupported list shape")
			return
		}
		if !seen[name+":"+model.String()] &&
			(primary[name] == nil || !types.Identical(primary[name], model) || isRuntimePointer(t.Target)) {
			fail("no scalar codec or marshal methods")
			return
		}
		if p := primary[name]; p != nil && !sameRuntimeType(p, model) &&
			(t.IsSlice() || t.IsOmittable) {
			fail("alternate scalar type in list or Omittable; primary type is " + p.String())
		}
	}
	for _, o := range slices.Concat(r.Objects, r.Inputs) {
		if o.IsReserved() {
			continue
		}
		for _, f := range o.Fields {
			if f.IsReserved() {
				continue
			}
			path := o.Name + "." + f.Name
			check(path, f.TypeReference, o.Kind == ast.InputObject)
			for _, arg := range f.Args {
				check(path+"("+arg.Name+")", arg.TypeReference, true)
			}
			if f.TypeReference != nil && f.TypeReference.Definition != nil &&
				f.TypeReference.Definition.Kind == ast.Object &&
				r.Schema != nil {
				def := f.TypeReference.Definition
				if (def == r.Schema.Subscription || def == r.Schema.Mutation) &&
					(o.Root || f.Type.Elem != nil) {
					problems = append(
						problems,
						fmt.Errorf(
							"exec.mode: runtime: %s: nested operation root %s is unsupported",
							path,
							def.Name,
						),
					)
				}
			}
		}
	}
	return problems
}

// The binder may load the same package in separate go/types universes.
func sameRuntimeType(
	a, b types.Type,
) bool {
	return types.Identical(a, b) || a.String() == b.String()
}

func runtimeBuiltin(name, standard string, model types.Type) bool {
	if model.String() == standard {
		return true
	}
	if name == "Int" {
		return model.String() == "int64" || model.String() == "int32"
	}
	basic, ok := model.Underlying().(*types.Basic)
	return name == "ID" && ok && (basic.Kind() == types.String || basic.Kind() == types.Int)
}

func runtimeDefaultFloat(t *config.TypeReference) bool {
	return t.Definition.Name == "Float" && t.Marshaler != nil &&
		t.Marshaler.Name() == "MarshalFloatContext" &&
		t.Marshaler.Pkg().Path() == "github.com/99designs/gqlgen/graphql"
}

func isRuntimePointer(t types.Type) bool { _, ok := types.Unalias(t).(*types.Pointer); return ok }

func (*runtimeDeclaration) PointerCodec(t *config.TypeReference) bool {
	return isRuntimePointer(t.Marshaler.Signature().Params().At(0).Type())
}

func pointerDecoder(t *config.TypeReference, wire types.Type) bool {
	fn, ok := t.Unmarshaler.Pkg().Scope().Lookup(t.Unmarshaler.Name()).(*types.Func)
	return ok && fn.Signature().Results().Len() == 2 &&
		sameRuntimeType(fn.Signature().Results().At(0).Type(), wire)
}
