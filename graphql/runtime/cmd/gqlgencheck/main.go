// Command gqlgencheck checks direct runtime schema registrations with go vet or an explicit SDL file.
package main

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"strings"

	"github.com/vektah/gqlparser/v2"
	gql "github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/unitchecker"
	"golang.org/x/tools/go/types/typeutil"

	"github.com/99designs/gqlgen/graphql/runtime/internal/subgraph"
)

var analyzer = &analysis.Analyzer{
	Name:      "gqlgencheck",
	Doc:       "check root resolvers, models and inputs against constant and embedded GraphQL schemas",
	Run:       run,
	FactTypes: []analysis.Fact{new(groupFact)},
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "check" {
		os.Exit(checkCommand(os.Args[2:], os.Stderr))
	}
	unitchecker.Main(analyzer)
}

const runtimePath = "github.com/99designs/gqlgen/graphql/runtime"

func callee(info *types.Info, c *ast.CallExpr) string {
	f := typeutil.StaticCallee(info, c)
	if f == nil || f.Pkg() == nil || f.Pkg().Path() != runtimePath {
		return ""
	}
	return f.Name()
}

func literal(info *types.Info, e ast.Expr) (string, bool) {
	v := info.Types[e].Value
	if v == nil || v.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(v), true
}

func run(pass *analysis.Pass) (any, error) {
	usesRuntime := false
	for _, pkg := range pass.Pkg.Imports() {
		if pkg.Path() == runtimePath {
			usesRuntime = true
			break
		}
	}
	if !usesRuntime {
		return nil, nil
	}
	if pass.ExportObjectFact != nil {
		exportGroups(pass)
	}
	files := embeddings(pass)
	visitSchemas(pass, "", func(c *ast.CallExpr) {
		source := schemaSource(pass, c.Args[0], files)
		if source == nil {
			return
		}
		schema, err := loadSchema(pass, c, source)
		if err != nil {
			pass.Reportf(c.Args[0].Pos(), "invalid GraphQL schema: %s", err)
			return
		}
		check(pass, c, schema)
	})
	return nil, nil
}

func loadSchema(pass *analysis.Pass, c *ast.CallExpr, sources ...*gql.Source) (*gql.Schema, error) {
	if callee(pass.TypesInfo, c) == "MustNewExecutableSchema" {
		return gqlparser.LoadSchema(sources...)
	}
	schema, _, err := subgraph.Load(sources...)
	return schema, err
}

// An empty function name includes package-level initializers.
func visitSchemas(pass *analysis.Pass, name string, visit func(*ast.CallExpr)) {
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			if name != "" {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Name.Name != name {
					continue
				}
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if ok && len(c.Args) > 0 {
					switch callee(pass.TypesInfo, c) {
					case "MustNewExecutableSchema",
						"MustNewFederatedSchema",
						"MustNewFederatedSchemaFor":
						visit(c)
					}
				}
				return true
			})
		}
	}
}

type registration struct {
	keys       []entityKey
	at, fn     token.Pos
	kind, name string
	goName     string
	typ        types.Type
	nilFn      bool
}

func describe(info *types.Info, arg ast.Expr) (registration, bool) {
	call, ok := ast.Unparen(arg).(*ast.CallExpr)
	if !ok {
		return registration{}, false
	}
	r := registration{at: call.Pos(), kind: callee(info, call)}
	if r.kind == "Objects" || r.kind == "Inputs" {
		ix, ok := ast.Unparen(call.Fun).(*ast.IndexExpr)
		if !ok {
			return r, false
		}
		r.typ = info.TypeOf(ix.Index)
		return r, true
	}
	switch r.kind {
	case "Complexity", "Resolvers", "Directives":
		r.typ = info.TypeOf(call.Args[0])
		return r, true
	case "ValidationSchema":
		r.nilFn = info.Types[call.Args[0]].IsNil()
		return r, true
	case "WorkerLimit":
		if v := info.Types[call.Args[0]].Value; v != nil && constant.BitLen(v) > 63 {
			r.kind, r.name = "InvalidGroup", "worker limit out of range"
		}
		return r, true
	case "Federation",
		"CallArgumentDirectivesWithNull",
		"OmitPanicHandler",
		"Stream",
		"MethodOrder",
		"ScalarVariant", "Getter", "EventStream", "PointerScalar":
		return r, true
	}
	if len(call.Args) == 0 {
		return r, false
	}
	r.name, ok = literal(info, call.Args[0])
	if !ok {
		return r, false
	}
	switch r.kind {
	case "Object", "ValueObject", "MapObject", "Interface", "Union", "Input", "Scalar", "Enum":
		ix, ok := ast.Unparen(call.Fun).(*ast.IndexExpr)
		if !ok {
			return r, false
		}
		r.typ = info.TypeOf(ix.Index)
		return r, true
	case "Entity", "EntityKeys", "EntityBatch", "InterfaceEntity":
		return describeEntity(info, call, r)
	case "EnumValues":
		params := info.TypeOf(call.Fun).(*types.Signature).Params()
		r.typ = params.At(3).Type().(*types.Map).Elem()
		return r, true
	case "Matrix", "ScalarFunc":
		// Use the instantiated marshal signature even when T was inferred.
		params := info.TypeOf(call.Fun).(*types.Signature).Params()
		r.typ = params.At(1).Type().(*types.Signature).Params().At(0).Type()
		if r.kind == "ScalarFunc" {
			r.nilFn = info.Types[call.Args[1]].IsNil() || info.Types[call.Args[2]].IsNil()
		}
		return r, true
	case "InputField",
		"ComputedMethod",
		"Computed",
		"Field",
		"Method",
		"Batch",
		"BatchArg",
		"Resolver",
		"ModelMethod",
		"OptionalString",
		"QueryReference", "BatchQueryReference", "StoredField":
		field, ok := literal(info, call.Args[1])
		if !ok {
			return r, false
		}
		r.name += "." + field
		switch r.kind {
		case "StoredField", "QueryReference", "BatchQueryReference":
			return r, true
		}
	case "MissingDirective", "SkipDirective", "StructTag":
		return r, true
	case "FieldName":
		field, known := literal(info, call.Args[1])
		r.goName, ok = literal(info, call.Args[2])
		r.name += "." + field
		return r, known && ok
	case "Query",
		"Mutation",
		"Subscription",
		"EventSubscription",
		"Directive",
		"ExecutableDirective":
	default:
		return r, false
	}
	i := len(call.Args) - 1
	r.fn = call.Args[i].Pos()
	r.nilFn = info.Types[call.Args[i]].IsNil()
	if wrapper, ok := ast.Unparen(call.Args[i]).(*ast.CallExpr); ok &&
		callee(info, wrapper) == "NoArgs" {
		r.nilFn = info.Types[wrapper.Args[0]].IsNil()
	}
	r.typ = info.TypeOf(call.Fun).(*types.Signature).Params().At(i).Type()
	return r, true
}

// check reports registration errors and returns whether all bindings were visible.
func check(pass *analysis.Pass, c *ast.CallExpr, s *gql.Schema) bool {
	if s.Query == nil && s.Mutation == nil && s.Subscription == nil {
		pass.Reportf(c.Pos(), "expected a root operation")
	}
	federated := callee(pass.TypesInfo, c) != "MustNewExecutableSchema"
	models := map[string]registration{}
	roots := map[string]*gql.Definition{
		"Query":        s.Query,
		"Mutation":     s.Mutation,
		"Subscription": s.Subscription,
	}
	var bindings []registration
	var registrations, directives, fields []registration
	overrides := map[string]string{}
	mapping := fieldMapping{names: map[string]string{}, used: map[string]bool{}}
	var renames []registration
	var validation bool
	var complexity registration
	// A dynamic binding could provide any missing resolver.
	list, complete := bindingList(pass, c)
	for _, r := range list {
		if r.kind == "Resolvers" {
			checkInferredFields(pass, s, r, list)
			return false
		}
	}
	for _, r := range list {
		switch r.kind {
		case "Query", "Mutation", "Subscription", "EventSubscription":
			bindings = append(bindings, r)
		case "Complexity":
			complexity = r
		case "ValidationSchema":
			if validation || r.nilFn {
				pass.Reportf(r.at, "invalid validation schema")
			}
			validation = true
		case "Matrix":
			models["[["+r.name+"!]!]!"] = r
		case "Object", "ValueObject", "MapObject",
			"Entity",
			"EntityKeys",
			"EntityBatch",
			"InterfaceEntity",
			"Interface",
			"Union",
			"Input",
			"Scalar",
			"ScalarFunc",
			"EnumValues",
			"Enum":
			if models[r.name].typ != nil {
				pass.Reportf(r.at, "duplicate type registration for %s", r.name)
				continue
			}
			models[r.name] = r
			registrations = append(registrations, r)
		case "Directive", "ExecutableDirective", "MissingDirective", "SkipDirective":
			directives = append(directives, r)
		case "InvalidGroup":
			pass.Reportf(r.at, "%s", r.name)
		case "CallArgumentDirectivesWithNull", "WorkerLimit", "OmitPanicHandler",
			"Stream", "MethodOrder", "ScalarVariant", "Getter", "EventStream", "PointerScalar":
			continue
		case "StructTag":
			if r.name == "" || mapping.tag != "" {
				pass.Reportf(r.at, "invalid struct tag %s", r.name)
				continue
			}
			mapping.tag = r.name
		case "FieldName":
			parent, name, _ := strings.Cut(r.name, ".")
			def := s.Types[parent]
			if r.goName == "" || def == nil || def.Fields.ForName(name) == nil ||
				mapping.names[r.name] != "" {
				pass.Reportf(r.at, "invalid field name for %s", r.name)
				continue
			}
			mapping.names[r.name] = r.goName
			renames = append(renames, r)
		default:
			if overrides[r.name] != "" {
				pass.Reportf(r.at, "duplicate resolver for %s", r.name)
				continue
			}
			overrides[r.name] = r.kind
			fields = append(fields, r)
		}
	}
	if t := complexity.typ; t != nil && t != types.Typ[types.UntypedNil] && !generic(t) {
		switch v := t.Underlying().(type) {
		case *types.Interface:
			// The concrete type is only known at startup.
		case *types.Pointer:
			if _, ok := v.Elem().Underlying().(*types.Struct); !ok {
				pass.Reportf(complexity.at, "Complexity expects a pointer to a struct")
			}
		default:
			pass.Reportf(complexity.at, "Complexity expects a pointer to a struct")
		}
	}
	for _, reg := range registrations {
		switch reg.kind {
		case "Entity", "EntityKeys", "EntityBatch", "InterfaceEntity":
			if !checkEntity(pass, s, reg, federated) {
				continue
			}
			if reg.kind == "InterfaceEntity" {
				checkAbstract(pass, s, models, reg, complete)
			} else {
				checkModel(pass, s, models, reg, overrides, mapping, complete)
			}
		case "Object", "ValueObject", "MapObject", "Input":
			checkModel(pass, s, models, reg, overrides, mapping, complete)
		case "Interface", "Union":
			checkAbstract(pass, s, models, reg, complete)
		case "Scalar", "Enum", "ScalarFunc":
			checkScalar(pass, s, reg, models[reg.name].typ)
		case "EnumValues":
			reg.kind = "ScalarFunc"
			checkScalar(pass, s, reg, reg.typ)
		}
	}
	for _, r := range renames {
		if complete && !mapping.used[r.name] {
			pass.Reportf(r.at, "FieldName requires a stored field %s", r.name)
		}
	}
	for _, field := range fields {
		checkField(pass, s, models, field, complete)
	}
	checkDirectives(pass, s, c, models, directives, complete, federated, overrides)
	seen := map[string]bool{}
	for _, b := range bindings {
		kind := b.kind
		if kind == "EventSubscription" {
			kind = "Subscription"
		}
		root := roots[kind]
		if root == nil || strings.HasPrefix(b.name, "__") || root.Fields.ForName(b.name) == nil {
			pass.Reportf(b.at, "unknown %s field %q", b.kind, b.name)
			continue
		}
		key := root.Name + "." + b.name
		if seen[key] {
			pass.Reportf(b.at, "duplicate resolver for %s", key)
			continue
		}
		seen[key] = true
		if b.nilFn {
			pass.Reportf(b.fn, "nil resolver for %s", key)
			continue
		}
		sig := b.typ.(*types.Signature)
		f := root.Fields.ForName(b.name)
		checkArgs(
			pass,
			b.fn,
			key,
			f.Arguments,
			s,
			models,
			sig.Params().At(1).Type(),
			complete,
			false,
		)
		result := sig.Results().At(0).Type()
		if kind == "Subscription" {
			event := b.kind == "EventSubscription"
			if (f.Directives.ForName("subscriptionContext") != nil) != event {
				pass.Reportf(b.at, "subscription context mismatch for %s", key)
				continue
			}
			result = result.(*types.Chan).Elem()
			if event {
				result = result.(*types.Named).TypeArgs().At(0)
			}
		}
		def := s.Types[f.Type.Name()]
		if complete && !def.BuiltIn && models[def.Name].typ == nil {
			pass.Reportf(b.at, "%s returns unregistered %s %s", key, def.Kind, def.Name)
		}
		if !ownCodec(def, result) {
			checkType(pass, b.fn, key+" result", s, models, f.Type, result)
		}
	}
	if complete {
		for _, root := range []*gql.Definition{s.Query, s.Mutation, s.Subscription} {
			if root == nil {
				continue
			}
			for _, f := range root.Fields {
				if federated && root == s.Query && (f.Name == "_service" || f.Name == "_entities") {
					continue
				}
				key := root.Name + "." + f.Name
				if !strings.HasPrefix(f.Name, "__") && !seen[key] {
					pass.Reportf(c.Pos(), "missing resolver for %s%s", key, schemaLocation(f))
				}
			}
		}
	}
	return complete
}

func checkArgs(
	pass *analysis.Pass,
	at token.Pos,
	key string,
	args gql.ArgumentDefinitionList,
	s *gql.Schema,
	models map[string]registration,
	t types.Type,
	complete, method bool,
) {
	if _, ok := types.Unalias(t).(*types.TypeParam); ok {
		return
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok || st.NumFields() != len(args) {
		pass.Reportf(at, "%s expects an argument struct with %d fields", key, len(args))
		return
	}
	seen := map[string]bool{}
	for field := range st.Fields() {
		name := strings.ToLower(field.Name())
		if !field.Exported() || seen[name] {
			pass.Reportf(
				at,
				"%s has an unexported or ambiguous argument field %s",
				key,
				field.Name(),
			)
			return
		}
		seen[name] = true
	}
	used := map[int]bool{}
	for _, arg := range args {
		slot := findField(st, arg.Name, "")
		if slot < 0 || used[slot] {
			pass.Reportf(at, "%s has no Go field for argument %s", key, arg.Name)
			continue
		}
		used[slot] = true
		got := st.Field(slot).Type()
		def := s.Types[arg.Type.Name()]
		if complete && !def.BuiltIn && models[def.Name].typ == nil {
			pass.Reportf(
				at,
				"%s.%s refers to unregistered GraphQL type %s",
				key,
				arg.Name,
				def.Name,
			)
			continue
		}
		// Model methods can consume defaulted custom scalars by value.
		if method && arg.DefaultValue != nil && arg.Type.Elem == nil &&
			(def.Kind == gql.Enum || def.Kind == gql.Scalar) &&
			models[def.Name].typ != nil &&
			types.Identical(models[def.Name].typ, got) {
			continue
		}
		checkType(pass, at, key+"."+arg.Name, s, models, arg.Type, got)
	}
}

// replacesBuiltin reports whether ScalarFunc can bind a built-in scalar to t.
func replacesBuiltin(name string, t types.Type) bool {
	switch {
	case t == nil:
		return false
	case name == "Int":
		return types.Identical(t, types.Typ[types.Int64]) ||
			types.Identical(t, types.Typ[types.Int32])
	case name == "ID":
		basic, ok := t.Underlying().(*types.Basic)
		return ok && basic.Kind() == types.String
	}
	return false
}

// schemaType returns the Go type of every use of a GraphQL type, or nil when
// it is not registered.
func schemaType(name string, models map[string]registration) types.Type {
	if builtin := builtinScalar(name); builtin != nil && !replacesBuiltin(name, models[name].typ) {
		return builtin
	}
	return models[name].typ
}

func builtinScalar(name string) types.Type {
	switch name {
	case "String", "ID":
		return types.Typ[types.String]
	case "Int":
		return types.Typ[types.Int]
	case "Boolean":
		return types.Typ[types.Bool]
	case "Float":
		return types.Typ[types.Float64]
	}
	return nil
}

func checkType(
	pass *analysis.Pass,
	at token.Pos,
	key string,
	s *gql.Schema,
	models map[string]registration,
	t *gql.Type,
	got types.Type,
) {
	name := t.Name()
	want := schemaType(name, models)
	if t.Elem != nil && t.Elem.Elem != nil {
		if matrix := models[t.String()]; matrix.kind == "Matrix" {
			want = matrix.typ
		}
	}
	if want == nil {
		return
	}
	elem := t
	for elem.Elem != nil {
		elem = elem.Elem
	}
	switch s.Types[name].Kind {
	case gql.Interface, gql.Union:
	case gql.Object:
		kind := models[name].kind
		if kind != "MapObject" && (kind != "ValueObject" || !elem.NonNull) {
			want = types.NewPointer(want)
		}
	case gql.Scalar:
		switch want.Underlying().(type) {
		case *types.Map, *types.Slice:
			// These types already represent null.
		default:
			if !elem.NonNull {
				want = types.NewPointer(want)
			}
		}
	default:
		if (t.Elem != nil && s.Types[name].Kind == gql.InputObject) ||
			(!elem.NonNull && !mapInput(want)) {
			want = types.NewPointer(want)
		}
	}
	for level := t; level.Elem != nil; level = level.Elem {
		want = types.NewSlice(want)
	}
	if !generic(got) && !generic(want) && !types.Identical(got, want) {
		q := types.RelativeTo(pass.Pkg)
		pass.Reportf(
			at,
			"%s (%s) expects %s, got %s",
			key,
			t,
			types.TypeString(want, q),
			types.TypeString(got, q),
		)
	}
}

// A generic helper can be instantiated with a matching concrete type.
func generic(t types.Type) bool {
	switch x := types.Unalias(t).(type) {
	case *types.TypeParam:
		return true
	case *types.Pointer:
		return generic(x.Elem())
	case *types.Slice:
		return generic(x.Elem())
	case *types.Named:
		for t := range x.TypeArgs().Types() {
			if generic(t) {
				return true
			}
		}
	}
	return false
}
