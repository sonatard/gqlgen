package main

import (
	"fmt"
	"go/ast"
	"go/types"

	gql "github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/tools/go/analysis"

	"github.com/99designs/gqlgen/graphql/runtime/internal/directives"
	"github.com/99designs/gqlgen/graphql/runtime/internal/names"
)

// The map input binding stores every declared field under its GraphQL name.
func mapInput(t types.Type) bool {
	return types.Identical(
		t,
		types.NewMap(types.Typ[types.String], types.Universe.Lookup("any").Type()),
	)
}

// fieldMapping holds the registered StructTag and FieldName options.
type fieldMapping struct {
	tag   string
	names map[string]string
	used  map[string]bool
}

func (m fieldMapping) find(st *types.Struct, key string, f *gql.FieldDefinition) int {
	name := f.Name
	if g, ok := directives.ParseGoField(f.Directives.ForName("goField")); ok && g.Name != "" {
		name = g.Name
	}
	if configured := m.names[key]; configured != "" {
		m.used[key] = true
		name = configured
	}
	return findField(st, name, m.tag)
}

func findField(st *types.Struct, name, tag string) int {
	return names.Find(st.NumFields(), func(i int) names.Field {
		f := st.Field(i)
		return names.Field{
			Name:     f.Name(),
			Tag:      st.Tag(i),
			Exported: f.Exported(),
			Embedded: f.Embedded(),
		}
	}, name, tag)
}

func checkModel(
	pass *analysis.Pass,
	s *gql.Schema,
	models map[string]registration,
	reg registration,
	overrides map[string]string,
	mapping fieldMapping,
	complete bool,
) {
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
	if reg.kind == "MapObject" {
		for _, f := range def.Fields {
			if g, _ := directives.ParseGoField(f.Directives.ForName("goField")); g.Batch {
				pass.Reportf(at, "MapObject cannot batch %s.%s", reg.name, f.Name)
			}
			if f.Type.String() != "String" {
				pass.Reportf(at, "expected nullable string %s.%s", reg.name, f.Name)
			}
		}
		return
	}
	t := reg.typ
	if generic(t) || (input && mapInput(t)) {
		return
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		pass.Reportf(at, "%s must be registered with a Go struct", reg.name)
		return
	}
	for _, f := range def.Fields {
		key := reg.name + "." + f.Name
		override := overrides[key]
		annotation := directives.FieldType(f.Directives.ForName("goField"))
		if g, _ := directives.ParseGoField(
			f.Directives.ForName("goField"),
		); g.Batch || !input && g.ForceResolver && override != "" &&
			override != "StoredField" {
			// The type only shapes the generated model.
			continue
		}
		if annotation != "" && override != "" {
			pass.Reportf(at, "@goField type requires a stored field %s", key)
			continue
		}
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
		slot := mapping.find(st, key, f)
		if slot == names.Missing {
			pass.Reportf(at, "%s has no matching exported Go field%s", key, schemaLocation(f))
			continue
		}
		if slot == names.Ambiguous {
			pass.Reportf(at, "%s matches multiple exported Go fields", key)
			continue
		}
		field := st.Field(slot)
		pos := at
		if field.Pkg() == pass.Pkg && field.Pos().IsValid() {
			pos = field.Pos()
		}
		got := field.Type()
		if annotation != "" {
			k := s.Types[f.Type.Name()].Kind
			if (k != gql.Scalar && k != gql.Enum) ||
				!validFieldType(got, f.Type, annotation, input, schemaType(f.Type.Name(), models)) {
				pass.Reportf(pos, "incompatible @goField type %s on %s", annotation, key)
			}
			continue
		}
		if complete && !s.Types[f.Type.Name()].BuiltIn && models[f.Type.Name()].typ == nil {
			pass.Reportf(pos, "%s refers to unregistered GraphQL type %s", key, f.Type.Name())
			continue
		}
		if input && !f.Type.NonNull && f.Type.Elem == nil && s.Types[f.Type.Name()].BuiltIn {
			if n, ok := types.Unalias(got).(*types.Named); ok && n.Obj().Pkg() != nil &&
				n.Obj().Pkg().Path() == "github.com/99designs/gqlgen/graphql" &&
				n.Obj().Name() == "Omittable" {
				checkType(pass, pos, key, s, models, f.Type, n.TypeArgs().At(0))
				continue
			}
		}
		if acceptsField(s, models, f.Type, got) {
			continue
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

// Expand before exporting facts so local and imported groups use the same
// field, model and duplicate-registration checks as individual bindings.
func expandModels(info *types.Info, call *ast.CallExpr, r registration) ([]registration, bool) {
	if generic(r.typ) || call.Ellipsis.IsValid() {
		return nil, false
	}
	invalid := func(msg string) ([]registration, bool) {
		return []registration{{kind: "InvalidGroup", name: msg, at: r.at}}, false
	}
	st, ok := r.typ.Underlying().(*types.Struct)
	if !ok {
		return invalid("model group must be a struct")
	}
	var stored []string
	for _, arg := range call.Args {
		name, ok := literal(info, arg)
		if !ok {
			return nil, false
		}
		stored = append(stored, name)
	}
	kind := "Object"
	if r.kind == "Inputs" {
		kind = "Input"
	}
	regs := make([]registration, 0, st.NumFields()*(1+len(stored)))
	for f := range st.Fields() {
		ptr, ok := types.Unalias(f.Type()).Underlying().(*types.Pointer)
		if !ok || !f.Exported() {
			return invalid("expected exported pointer field in model group: " + f.Name())
		}
		regs = append(regs, registration{at: r.at, kind: kind, name: f.Name(), typ: ptr.Elem()})
		for _, field := range stored {
			regs = append(
				regs,
				registration{at: r.at, kind: "StoredField", name: f.Name() + "." + field},
			)
		}
	}
	return regs, true
}

// Check the named codec on the model itself, not the schema-wide ID mapping.
// The type registered for the schema needs no codec of its own.
func validFieldType(t types.Type, field *gql.Type, name string, input bool, model types.Type) bool {
	_, pointer := types.Unalias(t).(*types.Pointer)
	n, ok := types.Unalias(withoutPointer(t)).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return false
	}
	_, slice := n.Underlying().(*types.Slice)
	if !directives.TypeMatches(
		name,
		n.Obj().Pkg().Path()+"."+n.Obj().Name(),
		pointer,
		slice,
		field,
	) {
		return false
	}
	if model != nil && types.Identical(n, model) {
		return true
	}
	if input {
		return implementsUnmarshaler(n)
	}
	return implementsMarshaler(t)
}
