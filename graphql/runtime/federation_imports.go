package runtime

import (
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// Normalize only the execution document. The router must receive the
// original import names and directives from _service.sdl.
func normalizeFederationImports(doc *ast.SchemaDocument) {
	aliases := make(map[string]string)
	for _, schemas := range []ast.SchemaDefinitionList{doc.Schema, doc.SchemaExtension} {
		for _, schema := range schemas {
			for _, link := range schema.Directives {
				if link.Name != "link" {
					continue
				}
				url, imports := link.Arguments.ForName("url"), link.Arguments.ForName("import")
				if url == nil || imports == nil || !strings.HasPrefix(url.Value.Raw, "https://specs.apollo.dev/federation/") {
					continue
				}
				for _, item := range imports.Value.Children {
					normalizeFederationImport(doc.Directives, aliases, item)
				}
			}
		}
	}
	if len(aliases) == 0 {
		return
	}
	normalize := func(ds ast.DirectiveList) {
		for _, d := range ds {
			if name := aliases[d.Name]; name != "" {
				d.Name = name
			}
		}
	}
	for _, defs := range []ast.DefinitionList{doc.Definitions, doc.Extensions} {
		for _, def := range defs {
			normalize(def.Directives)
			for _, field := range def.Fields {
				normalize(field.Directives)
			}
		}
	}
}

func normalizeFederationImport(directives ast.DirectiveDefinitionList, aliases map[string]string, item *ast.ChildValue) {
	v := item.Value
	if v.Kind != ast.ObjectValue {
		return
	}
	name, as := v.Children.ForName("name"), v.Children.ForName("as")
	if len(v.Children) != 2 || name == nil || as == nil || name.Kind != ast.StringValue || as.Kind != ast.StringValue || !strings.HasPrefix(as.Raw, "@") {
		panic("runtime: invalid federation directive import")
	}
	switch name.Raw {
	case "@key", "@external", "@requires":
	default:
		panic("runtime: unsupported federation import " + name.Raw)
	}
	alias := as.Raw[1:]
	if !validAlias(alias) || directives.ForName(alias) != nil || aliases[alias] != "" {
		panic("runtime: invalid federation alias " + as.Raw)
	}

	aliases[alias] = name.Raw[1:]
	item.Value = name
}

func validAlias(name string) bool {
	if name == "" || strings.HasPrefix(name, "__") {
		return false
	}
	for i, c := range name {
		if c != '_' && !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') && !(i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
