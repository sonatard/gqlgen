package main

import (
	"go/types"
	"strings"

	gql "github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/tools/go/analysis"
)

func checkField(
	pass *analysis.Pass,
	s *gql.Schema,
	models map[string]registration,
	reg registration,
	complete bool,
) {
	parent, name, _ := strings.Cut(reg.name, ".")
	def := s.Types[parent]
	at := reg.at
	kind, label, registration := gql.Object, "object", "an Object"
	if reg.kind == "InputField" {
		kind, label, registration = gql.InputObject, "input", "an Input"
	}
	if def == nil || def.Kind != kind || def.Fields.ForName(name) == nil {
		pass.Reportf(at, "unknown %s field %s", label, reg.name)
		return
	}
	f := def.Fields.ForName(name)
	if reg.kind == "QueryReference" || reg.kind == "BatchQueryReference" {
		return
	}
	if reg.kind == "StoredField" {
		if len(f.Arguments) == 0 {
			pass.Reportf(at, "StoredField %s requires GraphQL arguments", reg.name)
		}
		if complete && models[parent].typ == nil {
			pass.Reportf(at, "%s requires %s registration for %s", reg.name, registration, parent)
		}
		return
	}
	if reg.nilFn {
		pass.Reportf(reg.fn, "nil resolver for %s", reg.name)
		return
	}
	sig := reg.typ.(*types.Signature)
	parentIndex := 1
	if reg.kind == "Method" || reg.kind == "ComputedMethod" || reg.kind == "OptionalString" {
		parentIndex = 0
	}
	receiver := sig.Params().At(parentIndex).Type()
	result := sig.Results().At(0).Type()
	if reg.kind == "Batch" || reg.kind == "BatchArg" {
		// Compare each parent's result with the GraphQL field, not the whole batch.
		receiver = receiver.(*types.Slice).Elem()
		result = result.(*types.Slice).Elem()
	}
	if model := models[parent].typ; model != nil {
		want := types.NewPointer(model)
		if !generic(receiver) && !generic(want) && !types.Identical(receiver, want) {
			q := types.RelativeTo(pass.Pkg)
			pass.Reportf(
				reg.fn,
				"%s parent expects %s, got %s",
				reg.name,
				types.TypeString(want, q),
				types.TypeString(receiver, q),
			)
		}
	} else if complete {
		pass.Reportf(at, "%s requires %s registration for %s", reg.name, registration, parent)
	}
	if reg.kind == "InputField" {
		checkType(pass, reg.fn, reg.name+" value", s, models, f.Type, sig.Params().At(2).Type())
		return
	}
	switch reg.kind {
	case "OptionalString":
		if f.Type.String() != "String" || len(f.Arguments) != 0 {
			pass.Reportf(
				at,
				"OptionalString %s requires a nullable String without arguments",
				reg.name,
			)
		}
		return
	case "Resolver", "ModelMethod":
		checkArgs(
			pass,
			reg.fn,
			reg.name,
			f.Arguments,
			s,
			models,
			sig.Params().At(2).Type(),
			complete,
			reg.kind == "ModelMethod",
		)
	case "BatchArg":
		if len(f.Arguments) != 1 {
			pass.Reportf(at, "BatchArg %s requires one argument", reg.name)
			return
		}
		arg := f.Arguments[0]
		checkType(
			pass,
			reg.fn,
			reg.name+"."+arg.Name,
			s,
			models,
			arg.Type,
			sig.Params().At(2).Type(),
		)
	case "Field", "Method":
		if len(f.Arguments) != 1 || !requiredScalar(s, f.Arguments[0].Type) ||
			!requiredScalar(s, f.Type) {
			pass.Reportf(
				at,
				"%s %s requires one non-null built-in scalar argument and a non-null built-in scalar result",
				reg.kind,
				reg.name,
			)
			return
		}
		arg := f.Arguments[0]
		checkType(
			pass,
			reg.fn,
			reg.name+"."+arg.Name,
			s,
			models,
			arg.Type,
			sig.Params().At(parentIndex+1).Type(),
		)
	default:
		if len(f.Arguments) != 0 {
			pass.Reportf(
				at,
				"%s resolver for %s cannot accept GraphQL arguments",
				reg.kind,
				reg.name,
			)
		}
	}
	switch reg.kind {
	case "Resolver", "ModelMethod", "Computed", "ComputedMethod":
		if ownCodec(s.Types[f.Type.Name()], result) {
			return
		}
	}
	checkType(pass, reg.fn, reg.name+" result", s, models, f.Type, result)
}

func requiredScalar(s *gql.Schema, t *gql.Type) bool {
	def := s.Types[t.Name()]
	return t.NonNull && t.Elem == nil && def.Kind == gql.Scalar && def.BuiltIn
}
