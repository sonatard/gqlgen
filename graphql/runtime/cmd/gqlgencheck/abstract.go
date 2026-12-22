package main

import (
	"go/types"

	gql "github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/types/typeutil"
)

func checkAbstract(pass *analysis.Pass, s *gql.Schema, models map[string]types.Type, reg registration, complete bool) {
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
	t := models[reg.name]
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
		model := models[obj.Name]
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
			pass.Reportf(at, "%s (%s) does not implement %s", obj.Name, types.TypeString(ptr, types.RelativeTo(pass.Pkg)), reg.name)
			continue
		}
		if other := seen.Set(model, obj.Name); other != nil {
			pass.Reportf(at, "%s cannot distinguish %s and %s with the same Go model", reg.name, other, obj.Name)
		}
	}
}

// The generic Scalar constraint checks MarshalGQL. The runtime additionally
// requires *T to implement graphql.Unmarshaler.
func checkScalar(pass *analysis.Pass, s *gql.Schema, reg registration, t types.Type) {
	def := s.Types[reg.name]
	if reg.kind == "ScalarFunc" {
		_, ptr := t.Underlying().(*types.Pointer)
		if def == nil || def.Kind != gql.Scalar || ptr || reg.nilFn {
			pass.Reportf(reg.at, "invalid scalar %s", reg.name)
		} else if def.BuiltIn && !generic(t) && !types.Identical(t, builtinScalar(reg.name)) && !int64Binding(reg.name, t) {
			pass.Reportf(reg.at, "incompatible scalar %s", reg.name)
		}
		return
	}
	kind, label := gql.Scalar, "scalar"
	if reg.kind == "Enum" {
		kind, label = gql.Enum, "enum"
	}
	if def == nil || def.Kind != kind || def.BuiltIn || len(def.Directives) > 0 {
		pass.Reportf(reg.at, "invalid custom %s %s", label, reg.name)
		return
	}
	if generic(t) {
		return
	}
	if !implementsUnmarshaler(t) {
		pass.Reportf(reg.at, "%s %s requires UnmarshalGQL(any) error on *%s", label, reg.name, types.TypeString(t, types.RelativeTo(pass.Pkg)))
	}
}

func implementsUnmarshaler(t types.Type) bool {
	fn := types.NewFunc(0, nil, "UnmarshalGQL", types.NewSignatureType(nil, nil, nil,
		types.NewTuple(types.NewVar(0, nil, "", types.Universe.Lookup("any").Type())),
		types.NewTuple(types.NewVar(0, nil, "", types.Universe.Lookup("error").Type())), false))
	iface := types.NewInterfaceType([]*types.Func{fn}, nil).Complete()
	return types.Implements(types.NewPointer(t), iface)
}
