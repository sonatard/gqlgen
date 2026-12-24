package imports

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
)

// separateImports rewrites the imports of formatted source as one declaration for the
// packages in own, one for the rest of the standard library and one for the other packages, each
// after a fixed comment. The comments are there
// whatever the file imports, so that Git merges two branches of which one adds the first import
// of one group and one that of the other. In a single declaration, gofmt would indent the
// comments only if it has an import.
func separateImports(filename string, src []byte, own []string) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	offset := func(pos token.Pos) int { return fset.Position(pos).Offset }

	// Without imports, the comments go after the package clause.
	start, end := offset(file.Name.End()), offset(file.Name.End())
	var owned, std, others []string
	for i, decl := range file.Decls {
		if i == 0 {
			start = offset(decl.Pos())
		}
		end = offset(decl.End())
		for _, spec := range decl.(*ast.GenDecl).Specs {
			line := "\t" + string(src[offset(spec.Pos()):offset(spec.End())]) + "\n"
			path := strings.Trim(spec.(*ast.ImportSpec).Path.Value, "\"`")
			// Like goimports, take a first element with a dot for a domain.
			first, _, _ := strings.Cut(path, "/")
			switch {
			case slices.Contains(own, path):
				owned = append(owned, line)
			case strings.Contains(first, "."):
				others = append(others, line)
			default:
				std = append(std, line)
			}
		}
	}

	var buf bytes.Buffer
	buf.Write(src[:start])
	if len(file.Decls) == 0 {
		buf.WriteString("\n\n")
	}
	writeGroup := func(comment string, lines []string) {
		buf.WriteString(comment)
		if len(lines) > 0 {
			buf.WriteString("\nimport (\n" + strings.Join(lines, "") + ")")
		}
	}
	writeGroup("// Imports of the generated code", owned)
	buf.WriteString("\n\n")
	writeGroup("// Imports of the standard library", std)
	buf.WriteString("\n\n")
	writeGroup("// Imports of other packages", others)
	buf.Write(src[end:])
	return buf.Bytes(), nil
}
