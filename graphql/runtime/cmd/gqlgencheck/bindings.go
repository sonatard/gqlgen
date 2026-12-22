package main

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/types/typeutil"
)

// bindingList follows fresh slices only. Keep the original expressions so
// diagnostics and type information refer to the registration in its helper.
func bindingList(pass *analysis.Pass, c *ast.CallExpr) ([]registration, bool) {
	if !c.Ellipsis.IsValid() {
		return describeList(pass.TypesInfo, c.Args[1:])
	}
	info := pass.TypesInfo
	helpers := map[types.Object]*ast.CompositeLit{}
	var block []ast.Stmt
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if fn.Pos() < c.Pos() && c.End() < fn.End() {
				block = fn.Body.List
			}
			if lit := returnedLiteral(fn); lit != nil {
				helpers[info.Defs[fn.Name]] = lit
			}
		}
	}
	arg := ast.Unparen(c.Args[1])
	parts := []ast.Expr{arg}
	if id, ok := arg.(*ast.Ident); ok {
		var known bool
		parts, known = localParts(info, block, c, id)
		if !known {
			return nil, false
		}
	}
	var result []registration
	var imports map[string]*types.Package
	var expand func(ast.Expr) bool
	expand = func(e ast.Expr) bool {
		switch x := ast.Unparen(e).(type) {
		case *ast.CompositeLit:
			regs, ok := describeList(info, x.Elts)
			result = append(result, regs...)
			return ok
		case *ast.CallExpr:
			if isAppend(info, x) {
				return expand(x.Args[0]) && expand(x.Args[1])
			}
			fn := typeutil.StaticCallee(info, x)
			// A variadic expansion of a slice of groups may be dynamic.
			if fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "slices" &&
				fn.Name() == "Concat" &&
				!x.Ellipsis.IsValid() {
				for _, group := range x.Args {
					if !expand(group) {
						return false
					}
				}
				return true
			}
			if lit := helpers[fn]; lit != nil {
				return expand(lit)
			}
			if fn != nil && fn.Pkg() != pass.Pkg && fn.Signature().Recv() == nil &&
				pass.ImportObjectFact != nil {
				var fact groupFact
				if !pass.ImportObjectFact(fn, &fact) {
					return false
				}
				if imports == nil {
					imports = typeImports(pass.Pkg)
				}
				regs, ok := fact.read(imports, fn, x.Pos())
				result = append(result, regs...)
				return ok
			}
		}
		return false
	}
	for _, part := range parts {
		if !expand(part) {
			return nil, false
		}
	}
	return result, true
}

// localParts accepts a declaration followed by zero or more assignments of
// the form bindings = append(bindings, group()...) and a direct return.
// Reject other uses, including aliases passed to a group or the SDL loader.
func localParts(
	info *types.Info,
	block []ast.Stmt,
	c *ast.CallExpr,
	id *ast.Ident,
) ([]ast.Expr, bool) {
	var parts []ast.Expr
	obj := info.Uses[id]
	allowed := map[*ast.Ident]bool{id: true}
	started := false
	for _, stmt := range block {
		if !started {
			switch s := stmt.(type) {
			case *ast.DeclStmt:
				d, ok := s.Decl.(*ast.GenDecl)
				if !ok || d.Tok != token.VAR || len(d.Specs) != 1 {
					continue
				}
				v := d.Specs[0].(*ast.ValueSpec)
				if len(v.Names) != 1 || info.Defs[v.Names[0]] != obj {
					continue
				}
				parts = append(parts, v.Values...)
			case *ast.AssignStmt:
				if s.Tok != token.DEFINE || len(s.Lhs) != 1 {
					continue
				}
				name, ok := s.Lhs[0].(*ast.Ident)
				if !ok || info.Defs[name] != obj {
					continue
				}
				parts = append(parts, s.Rhs...)
			default:
				continue
			}
			started = true
			continue
		}
		if ret, ok := stmt.(*ast.ReturnStmt); ok && len(ret.Results) == 1 &&
			ast.Unparen(ret.Results[0]) == c {
			for use, target := range info.Uses {
				if target == obj && !allowed[use] {
					return nil, false
				}
			}
			return parts, true
		}
		assign, ok := stmt.(*ast.AssignStmt)
		if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 {
			return nil, false
		}
		lhs, _ := assign.Lhs[0].(*ast.Ident)
		call, ok := ast.Unparen(assign.Rhs[0]).(*ast.CallExpr)
		if info.Uses[lhs] != obj || !ok || !isAppend(info, call) {
			return nil, false
		}
		base, _ := ast.Unparen(call.Args[0]).(*ast.Ident)
		if info.Uses[base] != obj {
			return nil, false
		}
		allowed[lhs], allowed[base] = true, true
		parts = append(parts, call.Args[1])
	}
	return nil, false
}

func isAppend(info *types.Info, c *ast.CallExpr) bool {
	id, ok := ast.Unparen(c.Fun).(*ast.Ident)
	return ok && info.Uses[id] == types.Universe.Lookup("append") && c.Ellipsis.IsValid() &&
		len(c.Args) == 2
}
