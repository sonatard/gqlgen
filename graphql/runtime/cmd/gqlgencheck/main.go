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
)

var analyzer = &analysis.Analyzer{
	Name: "gqlgencheck",
	Doc:  "check root resolvers, models and inputs against constant and embedded GraphQL schemas",
	Run:  run,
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
	files := embeddings(pass)
	visitSchemas(pass, "", func(c *ast.CallExpr) {
		source := schemaSource(pass, c.Args[0], files)
		if source == nil {
			return
		}
		schema, err := gqlparser.LoadSchema(source)
		if err != nil {
			pass.Reportf(c.Args[0].Pos(), "invalid GraphQL schema: %s", err)
			return
		}
		check(pass, c, schema)
	})
	return nil, nil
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
				if ok && len(c.Args) > 0 && callee(pass.TypesInfo, c) == "MustNewExecutableSchema" {
					visit(c)
				}
				return true
			})
		}
	}
}

type registration struct {
	call       *ast.CallExpr
	kind, name string
}

// check reports registration errors and returns whether all bindings were visible.
func check(pass *analysis.Pass, c *ast.CallExpr, s *gql.Schema) bool {
	if s.Query == nil && s.Mutation == nil && s.Subscription == nil {
		pass.Reportf(c.Pos(), "expected a root operation")
	}
	info := pass.TypesInfo
	models := map[string]types.Type{}
	roots := map[string]*gql.Definition{"Query": s.Query, "Mutation": s.Mutation, "Subscription": s.Subscription}
	var bindings []registration
	var registrations, directives, fields []registration
	overrides := map[string]string{}
	// A dynamic binding could provide any missing resolver.
	complete := !c.Ellipsis.IsValid()
	for _, arg := range c.Args[1:] {
		call, ok := ast.Unparen(arg).(*ast.CallExpr)
		if !ok {
			complete = false
			continue
		}
		kind := callee(info, call)
		if kind == "CallArgumentDirectivesWithNull" {
			continue
		}
		if len(call.Args) == 0 {
			complete = false
			continue
		}
		name, known := literal(info, call.Args[0])
		if !known {
			complete = false
			continue
		}
		switch kind {
		case "Query", "Mutation", "Subscription":
			bindings = append(bindings, registration{call, kind, name})
		case "Object", "Interface", "Union", "Input", "Scalar", "Enum":
			if ix, ok := ast.Unparen(call.Fun).(*ast.IndexExpr); ok {
				if models[name] != nil {
					pass.Reportf(call.Pos(), "duplicate type registration for %s", name)
					continue
				}
				models[name] = info.TypeOf(ix.Index)
				registrations = append(registrations, registration{call, kind, name})
			}
		case "InputField", "ComputedMethod", "Computed", "Field", "Method", "Batch", "BatchArg", "Resolver", "ModelMethod", "OptionalString", "StoredField":
			if len(call.Args) < 2 {
				complete = false
				continue
			}
			field, ok := literal(info, call.Args[1])
			if !ok {
				complete = false
				continue
			}
			key := name + "." + field
			if overrides[key] != "" {
				pass.Reportf(call.Pos(), "duplicate resolver for %s", key)
				continue
			}
			overrides[key] = kind
			fields = append(fields, registration{call, kind, key})
		case "Directive", "ExecutableDirective", "MissingDirective":
			directives = append(directives, registration{call, kind, name})
		default:
			complete = false
		}
	}
	for _, reg := range registrations {
		switch reg.kind {
		case "Object", "Input":
			checkModel(pass, s, models, reg, overrides, complete)
		case "Interface", "Union":
			checkAbstract(pass, s, models, reg, complete)
		case "Scalar", "Enum":
			checkScalar(pass, s, reg, models[reg.name])
		}
	}
	for _, field := range fields {
		checkField(pass, s, models, field, complete)
	}
	checkDirectives(pass, s, c, models, directives, complete)
	seen := map[string]bool{}
	for _, b := range bindings {
		root := roots[b.kind]
		if root == nil || strings.HasPrefix(b.name, "__") || root.Fields.ForName(b.name) == nil {
			pass.Reportf(b.call.Pos(), "unknown %s field %q", b.kind, b.name)
			continue
		}
		key := root.Name + "." + b.name
		if seen[key] {
			pass.Reportf(b.call.Pos(), "duplicate resolver for %s", key)
			continue
		}
		seen[key] = true
		if len(b.call.Args) != 2 {
			continue
		}
		if info.Types[b.call.Args[1]].IsNil() {
			pass.Reportf(b.call.Args[1].Pos(), "nil resolver for %s", key)
			continue
		}
		sig := info.TypeOf(b.call.Fun).(*types.Signature).Params().At(1).Type().(*types.Signature)
		f := root.Fields.ForName(b.name)
		checkArgs(pass, b.call.Args[1], key, f.Arguments, s, models, sig.Params().At(1).Type(), complete, false)
		result := sig.Results().At(0).Type()
		if b.kind == "Subscription" {
			result = result.(*types.Chan).Elem()
		}
		def := s.Types[f.Type.Name()]
		if complete && !def.BuiltIn && models[def.Name] == nil {
			pass.Reportf(b.call.Pos(), "%s returns unregistered %s %s", key, def.Kind, def.Name)
		}
		checkType(pass, b.call.Args[1].Pos(), key+" result", s, models, f.Type, result)
	}
	if complete {
		for _, root := range []*gql.Definition{s.Query, s.Mutation, s.Subscription} {
			if root == nil {
				continue
			}
			for _, f := range root.Fields {
				key := root.Name + "." + f.Name
				if !strings.HasPrefix(f.Name, "__") && !seen[key] {
					pass.Reportf(c.Pos(), "missing resolver for %s%s", key, schemaLocation(f))
				}
			}
		}
	}
	return complete
}

func checkArgs(pass *analysis.Pass, at ast.Expr, key string, args gql.ArgumentDefinitionList, s *gql.Schema, models map[string]types.Type, t types.Type, complete, method bool) {
	if _, ok := types.Unalias(t).(*types.TypeParam); ok {
		return
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok || st.NumFields() != len(args) {
		pass.Reportf(at.Pos(), "%s expects an argument struct with %d fields", key, len(args))
		return
	}
	fields := map[string]types.Type{}
	for i := range st.NumFields() {
		field := st.Field(i)
		name := strings.ToLower(field.Name())
		if !field.Exported() || fields[name] != nil {
			pass.Reportf(at.Pos(), "%s has an unexported or ambiguous argument field %s", key, field.Name())
			return
		}
		fields[name] = field.Type()
	}
	for _, arg := range args {
		name := strings.ToLower(arg.Name)
		got := fields[name]
		if got == nil {
			pass.Reportf(at.Pos(), "%s has no Go field for argument %s", key, arg.Name)
			continue
		}
		delete(fields, name)
		if def := s.Types[arg.Type.Name()]; complete && !def.BuiltIn && models[def.Name] == nil {
			pass.Reportf(at.Pos(), "%s.%s refers to unregistered GraphQL type %s", key, arg.Name, def.Name)
			continue
		}
		// Model methods can consume defaulted custom scalars by value.
		if def := s.Types[arg.Type.Name()]; method && arg.DefaultValue != nil && arg.Type.Elem == nil &&
			(def.Kind == gql.Enum || def.Kind == gql.Scalar) && models[def.Name] != nil && types.Identical(models[def.Name], got) {
			continue
		}
		checkType(pass, at.Pos(), key+"."+arg.Name, s, models, arg.Type, got)
	}
}

func checkType(pass *analysis.Pass, at token.Pos, key string, s *gql.Schema, models map[string]types.Type, t *gql.Type, got types.Type) {
	if t.Elem != nil && t.Elem.Elem != nil {
		pass.Reportf(at, "%s uses unsupported nested list %s", key, t)
		return
	}
	name := t.Name()
	want := models[name]
	switch name {
	case "String", "ID":
		want = types.Typ[types.String]
	case "Int":
		want = types.Typ[types.Int]
	case "Boolean":
		want = types.Typ[types.Bool]
	case "Float":
		want = types.Typ[types.Float64]
	}
	if want == nil {
		return
	}
	elem := t
	if t.Elem != nil {
		elem = t.Elem
	}
	switch s.Types[name].Kind {
	case gql.Interface, gql.Union:
	case gql.Object:
		want = types.NewPointer(want)
	default:
		if !elem.NonNull || (t.Elem != nil && s.Types[name].Kind == gql.InputObject) {
			want = types.NewPointer(want)
		}
	}
	if t.Elem != nil {
		want = types.NewSlice(want)
	}
	if !generic(got) && !generic(want) && !types.Identical(got, want) {
		q := types.RelativeTo(pass.Pkg)
		pass.Reportf(at, "%s (%s) expects %s, got %s", key, t, types.TypeString(want, q), types.TypeString(got, q))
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
		for i := range x.TypeArgs().Len() {
			if generic(x.TypeArgs().At(i)) {
				return true
			}
		}
	}
	return false
}
