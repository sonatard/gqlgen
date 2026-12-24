package main

import (
	"go/types"

	gql "github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/types/typeutil"
)

func checkAbstract(
	pass *analysis.Pass,
	s *gql.Schema,
	models map[string]registration,
	reg registration,
	complete bool,
) {
	def := s.Types[reg.name]
	kind := gql.Interface
	if reg.kind == "Union" {
		kind = gql.Union
	}
	at := reg.at
	if def == nil || def.Kind != kind {
		pass.Reportf(at, "%s registration %q does not match a GraphQL %s", reg.kind, reg.name, kind)
		return
	}
	t := models[reg.name].typ
	if generic(t) {
		return
	}
	iface, ok := t.Underlying().(*types.Interface)
	if !ok {
		pass.Reportf(at, "%s must be registered with a Go interface", reg.name)
		return
	}
	// The runtime dispatches on *T. Identical Go types, including aliases,
	// cannot select distinct GraphQL objects in the same abstract type.
	var seen typeutil.Map
	for _, obj := range s.GetPossibleTypes(def) {
		if obj.Kind != gql.Object {
			continue
		}
		model := models[obj.Name].typ
		if model == nil {
			if complete {
				pass.Reportf(at, "%s is missing an Object registration for %s", reg.name, obj.Name)
			}
			continue
		}
		if generic(model) {
			continue
		}
		ptr := types.NewPointer(model)
		if !types.Implements(ptr, iface) {
			pass.Reportf(
				at,
				"%s (%s) does not implement %s",
				obj.Name,
				types.TypeString(ptr, types.RelativeTo(pass.Pkg)),
				reg.name,
			)
			continue
		}
		if other := seen.Set(model, obj.Name); other != nil {
			pass.Reportf(
				at,
				"%s cannot distinguish %s and %s with the same Go model",
				reg.name,
				other,
				obj.Name,
			)
		}
	}
}

// The generic Scalar constraint checks MarshalGQL. The runtime additionally
// requires *T to implement graphql.Unmarshaler.
func checkScalar(pass *analysis.Pass, s *gql.Schema, reg registration, t types.Type) {
	def := s.Types[reg.name]
	if reg.kind == "ScalarFunc" {
		_, ptr := t.Underlying().(*types.Pointer)
		if def == nil || !def.IsLeafType() || ptr || reg.nilFn {
			pass.Reportf(reg.at, "invalid scalar %s", reg.name)
		} else if def.BuiltIn && !generic(t) && !types.Identical(t, builtinScalar(reg.name)) && !replacesBuiltin(reg.name, t) {
			pass.Reportf(reg.at, "incompatible scalar %s", reg.name)
		}
		return
	}
	kind, label := gql.Scalar, "scalar"
	if reg.kind == "Enum" {
		kind, label = gql.Enum, "enum"
	}
	if def == nil || def.Kind != kind || def.BuiltIn {
		pass.Reportf(reg.at, "invalid custom %s %s", label, reg.name)
		return
	}
	if generic(t) {
		return
	}
	if _, ptr := t.Underlying().(*types.Pointer); ptr || !implementsUnmarshaler(t) {
		pass.Reportf(
			reg.at,
			"%s %s requires UnmarshalGQL(any) error on *%s",
			label,
			reg.name,
			types.TypeString(t, types.RelativeTo(pass.Pkg)),
		)
	}
}

// acceptsField reports whether a model field can hold t even though its Go type
// is not the one registered for the schema. As in the generator, a scalar or
// enum type with its own codec fits, and so does a difference in pointers.
func acceptsField(s *gql.Schema, models map[string]registration, t *gql.Type, got types.Type) bool {
	def := s.Types[t.Name()]
	if ownCodec(def, got) {
		return true
	}
	want := schemaType(def.Name, models)
	if want == nil || (!def.IsLeafType() && (def.Kind != gql.InputObject || mapInput(want))) {
		return false
	}
	got = withoutPointer(got)
	if t.Elem != nil && def.IsLeafType() && !ownCodec(def, want) {
		return false
	}
	for ; t.Elem != nil; t = t.Elem {
		slice, ok := types.Unalias(got).(*types.Slice)
		if !ok {
			return false
		}
		got = withoutPointer(slice.Elem())
	}
	return types.Identical(got, want)
}

// ownCodec reports whether t is a type for def that marshals and unmarshals itself.
func ownCodec(def *gql.Definition, t types.Type) bool {
	return def.IsLeafType() && implementsMarshaler(t) && implementsUnmarshaler(withoutPointer(t))
}

func withoutPointer(t types.Type) types.Type {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

func implementsMarshaler(t types.Type) bool {
	m, _, _ := types.LookupFieldOrMethod(t, false, nil, "MarshalGQL")
	if m == nil {
		return false
	}
	sig, ok := m.Type().(*types.Signature)
	if !ok || sig.Params().Len() != 1 || sig.Results().Len() != 0 {
		return false
	}
	w, ok := types.Unalias(sig.Params().At(0).Type()).(*types.Named)
	return ok && w.Obj().Pkg() != nil && w.Obj().Pkg().Path() == "io" && w.Obj().Name() == "Writer"
}

func implementsUnmarshaler(t types.Type) bool {
	fn := types.NewFunc(0, nil, "UnmarshalGQL", types.NewSignatureType(nil, nil, nil,
		types.NewTuple(types.NewVar(0, nil, "", types.Universe.Lookup("any").Type())),
		types.NewTuple(types.NewVar(0, nil, "", types.Universe.Lookup("error").Type())), false))
	iface := types.NewInterfaceType([]*types.Func{fn}, nil).Complete()
	return types.Implements(types.NewPointer(t), iface)
}
