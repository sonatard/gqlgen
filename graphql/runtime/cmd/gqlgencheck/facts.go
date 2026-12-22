package main

import (
	"bytes"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/gcexportdata"
)

// An object fact belongs to an exported registration helper. Encode the
// instantiated signatures as Go export data to preserve named model types,
// struct fields and method sets even when absent from the public API.
type groupFact struct {
	Bindings []bindingFact
	Types    []byte
}

type keyFact struct {
	Fields string
	NilFn  bool
}
type bindingFact struct {
	Keys       []keyFact
	Kind, Name string
	GoName     string
	NilFn      bool
}

func (*groupFact) AFact() {}

func returnedLiteral(fn *ast.FuncDecl) *ast.CompositeLit {
	if fn.Body == nil || fn.Recv != nil || fn.Type.TypeParams != nil || len(fn.Body.List) != 1 {
		return nil
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return nil
	}
	lit, _ := ast.Unparen(ret.Results[0]).(*ast.CompositeLit)
	return lit
}

func describeList(info *types.Info, args []ast.Expr) ([]registration, bool) {
	var regs []registration
	complete := true
	for _, arg := range args {
		r, ok := describe(info, arg)
		if !ok {
			complete = false
			continue
		}
		if r.kind == "Objects" || r.kind == "Inputs" {
			group, ok := expandModels(info, ast.Unparen(arg).(*ast.CallExpr), r)
			complete = complete && ok
			regs = append(regs, group...)
			continue
		}
		regs = append(regs, r)
	}
	return regs, complete
}

func exportGroups(pass *analysis.Pass) {
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !fn.Name.IsExported() {
				continue
			}
			lit := returnedLiteral(fn)
			if lit == nil {
				continue
			}
			slice, ok := pass.TypesInfo.TypeOf(lit).Underlying().(*types.Slice)
			if !ok {
				continue
			}
			elem, ok := types.Unalias(slice.Elem()).(*types.Named)
			if !ok || elem.Obj().Pkg() == nil || elem.Obj().Pkg().Path() != runtimePath ||
				elem.Obj().Name() != "Binding" {
				continue
			}
			regs, ok := describeList(pass.TypesInfo, lit.Elts)
			if !ok {
				continue
			}
			obj := pass.TypesInfo.Defs[fn.Name]
			pkg := types.NewPackage(groupPath(obj), "bindings")
			var fact groupFact
			for i, r := range regs {
				b := bindingFact{Kind: r.kind, Name: r.name, GoName: r.goName, NilFn: r.nilFn}
				for j, k := range r.keys {
					b.Keys = append(b.Keys, keyFact{k.fields, k.nilFn})
					pkg.Scope().
						Insert(types.NewVar(token.NoPos, pkg, "K"+strconv.Itoa(i)+"_"+strconv.Itoa(j), k.args))
				}
				fact.Bindings = append(fact.Bindings, b)
				if r.typ != nil {
					pkg.Scope().Insert(types.NewVar(token.NoPos, pkg, "B"+strconv.Itoa(i), r.typ))
				}
			}
			var b bytes.Buffer
			if err := gcexportdata.Write(&b, pass.Fset, pkg); err != nil {
				continue
			}
			fact.Types = b.Bytes()
			pass.ExportObjectFact(obj, &fact)
		}
	}
}

func groupPath(obj types.Object) string { return obj.Pkg().Path() + "#" + obj.Name() }

// Use private scopes for decoding. Reuse the type names visible to the
// constructor without adding helper-private declarations to its packages.
func typeImports(root *types.Package) map[string]*types.Package {
	imports := map[string]*types.Package{}
	var visit func(*types.Package)
	visit = func(p *types.Package) {
		if imports[p.Path()] != nil {
			return
		}
		clone := types.NewPackage(p.Path(), p.Name())
		imports[p.Path()] = clone
		for _, name := range p.Scope().Names() {
			if t, ok := p.Scope().Lookup(name).(*types.TypeName); ok {
				clone.Scope().Insert(types.NewTypeName(token.NoPos, clone, name, t.Type()))
			}
		}
		for _, child := range p.Imports() {
			visit(child)
		}
	}
	visit(root)
	return imports
}

func (f *groupFact) read(
	imports map[string]*types.Package,
	fn *types.Func,
	at token.Pos,
) ([]registration, bool) {
	path := groupPath(fn)
	pkg := imports[path]
	if pkg == nil {
		var err error
		pkg, err = gcexportdata.Read(bytes.NewReader(f.Types), token.NewFileSet(), imports, path)
		if err != nil {
			return nil, false
		}
	}
	var regs []registration
	for i, b := range f.Bindings {
		r := registration{
			at:     at,
			fn:     at,
			kind:   b.Kind,
			name:   b.Name,
			goName: b.GoName,
			nilFn:  b.NilFn,
		}
		for j, k := range b.Keys {
			v := pkg.Scope().Lookup("K" + strconv.Itoa(i) + "_" + strconv.Itoa(j))
			if v == nil {
				return nil, false
			}
			r.keys = append(r.keys, entityKey{k.Fields, v.Type(), k.NilFn})
		}
		if v := pkg.Scope().Lookup("B" + strconv.Itoa(i)); v != nil {
			r.typ = v.Type()
		}
		regs = append(regs, r)
	}
	return regs, true
}
