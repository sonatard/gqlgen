package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	gql "github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/tools/go/analysis"
)

type embedFile struct{ dir, name string }

// Resolve names by object identity so a local variable shadowing an embedded
// schema cannot accidentally inherit its contents.
func embeddings(pass *analysis.Pass) map[types.Object]embedFile {
	files := map[types.Object]embedFile{}
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			d, ok := decl.(*ast.GenDecl)
			if !ok || d.Tok != token.VAR {
				continue
			}
			for _, spec := range d.Specs {
				v := spec.(*ast.ValueSpec)
				if len(v.Names) != 1 {
					continue
				}
				doc := v.Doc
				if doc == nil && !d.Lparen.IsValid() {
					doc = d.Doc
				}
				if doc == nil {
					continue
				}
				for _, c := range doc.List {
					text, ok := strings.CutPrefix(c.Text, "//go:embed")
					if !ok || text == "" || (text[0] != ' ' && text[0] != '\t') {
						continue
					}
					name := strings.TrimSpace(text)
					if quoted, err := strconv.Unquote(name); err == nil {
						name = quoted
					} else if strings.ContainsAny(name, " \t") {
						continue
					}
					name = strings.TrimPrefix(name, "all:")
					if !fs.ValidPath(name) || strings.ContainsAny(name, "*?[\\") {
						continue
					}
					obj := pass.TypesInfo.Defs[v.Names[0]]
					dir := filepath.Dir(pass.Fset.PositionFor(v.Pos(), false).Filename)
					files[obj] = embedFile{dir, name}
				}
			}
		}
	}
	// A write or address escape makes the original contents unreliable.
	if len(files) > 0 {
		for _, file := range pass.Files {
			invalidate := func(expr ast.Expr) {
				if id, ok := ast.Unparen(expr).(*ast.Ident); ok {
					delete(files, pass.TypesInfo.ObjectOf(id))
				}
			}
			ast.Inspect(file, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.AssignStmt:
					for _, lhs := range x.Lhs {
						invalidate(lhs)
					}
				case *ast.UnaryExpr:
					if x.Op == token.AND {
						invalidate(x.X)
					}
				case *ast.RangeStmt:
					if x.Key != nil {
						invalidate(x.Key)
					}
					if x.Value != nil {
						invalidate(x.Value)
					}
				}
				return true
			})
		}
	}
	return files
}

func schemaSource(
	pass *analysis.Pass,
	expr ast.Expr,
	files map[types.Object]embedFile,
) *gql.Source {
	if value, ok := literal(pass.TypesInfo, expr); ok {
		return &gql.Source{Input: value}
	}
	id, ok := ast.Unparen(expr).(*ast.Ident)
	if !ok {
		return nil
	}
	file, ok := files[pass.TypesInfo.ObjectOf(id)]
	if !ok {
		return nil
	}
	// go vet does not normally list embedded SDL in Pass.OtherFiles. Limit
	// direct reads to a literal embed path beneath the declaring package.
	root, err := os.OpenRoot(file.dir)
	if err == nil {
		defer root.Close()
		var data []byte
		data, err = root.ReadFile(filepath.FromSlash(file.name))
		if err == nil {
			return &gql.Source{Name: file.name, Input: string(data)}
		}
	}
	pass.Reportf(expr.Pos(), "cannot read embedded GraphQL schema %s: %v", file.name, err)
	return nil
}
