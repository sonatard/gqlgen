package tablecodegen

import (
	"slices"
	"strings"
	"unicode"

	"github.com/99designs/gqlgen/codegen"
	"github.com/99designs/gqlgen/codegen/config"
)

// TablePart holds the fields of an object that one schema file declares, when several do
// with extend type, as they often do for the query type. In the follow-schema layout the
// file generated for the schema file resolves them, by their index in the part, so that a
// field added to one file leaves the code of the others as it is.
type TablePart struct {
	Object *codegen.Object
	Fields []*codegen.Field
	// Func is the name of the generated tableimpl.Resolve of the part.
	Func string
}

// tableSplit reports whether the fields of o are resolved by the parts of tableParts.
func (d *Data) tableSplit(o *codegen.Object) bool {
	if d.Config.Exec.Layout != config.ExecLayoutFollowSchema || !d.TableObjectSparse(o) ||
		d.TableLinkStruct(o) {
		return false
	}
	return slices.ContainsFunc(o.Fields, func(f *codegen.Field) bool {
		return d.tableFieldFile(o, f) != filename(o.Position, d.Config)
	})
}

// TableSplit is tableSplit for the templates.
func (d *Data) TableSplit(o *codegen.Object) bool { return d.tableSplit(o) }

// tableFieldFile returns the name of the generated file of the schema file that declares
// the field f of o: that of o for the fields that no file declares, such as __schema.
func (d *Data) tableFieldFile(o *codegen.Object, f *codegen.Field) string {
	if f.IsReserved() || f.Position == nil || f.Position.Src == nil || f.Position.Src.BuiltIn {
		return filename(o.Position, d.Config)
	}
	return filename(f.Position, d.Config)
}

// tableParts returns the parts of the objects by the generated file that holds them.
func (d *Data) tableParts() map[string][]*TablePart {
	res := map[string][]*TablePart{}
	for _, o := range d.Objects {
		if !d.tableSplit(o) {
			continue
		}
		byFile := map[string]*TablePart{}
		names := map[string]bool{}
		for _, f := range o.Fields {
			file := d.tableFieldFile(o, f)
			p := byFile[file]
			if p == nil {
				name := strings.TrimPrefix(d.TableFunc(o), "_") + "_" + fileIdentifier(file)
				for d.Config.Schema.Types[name] != nil || names[name] {
					name += "_"
				}
				names[name] = true
				p = &TablePart{Object: o, Func: "_" + name}
				byFile[file] = p
				res[file] = append(res[file], p)
			}
			p.Fields = append(p.Fields, f)
		}
	}
	return res
}

// fileIdentifier returns the name of a generated file as a part of a Go identifier.
func fileIdentifier(file string) string {
	file = strings.TrimSuffix(strings.TrimSuffix(file, ".go"), ".generated")
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return '_'
	}, file)
}

// TableParts returns the parts that the file of d resolves.
func (d *Data) TableParts() []*TablePart { return d.parts }

// TablePartFuncs returns the names of the functions that register the parts, one per file.
func (d *Data) TablePartFuncs() []string {
	var res []string
	for _, parts := range d.info.partsByFile {
		res = append(res, d.TablePartsFunc(parts))
	}
	slices.Sort(res)
	return res
}

// TablePartsFunc returns the name of the function that registers parts, those of a file:
// it is named after its first part, whose name is unique.
func (d *Data) TablePartsFunc(parts []*TablePart) string {
	return "extend" + parts[0].Func
}

// TablePartOverrides is TableObjectOverrides for the fields of p.
func (d *Data) TablePartOverrides(p *TablePart) []*codegen.Field {
	return slices.DeleteFunc(d.TableObjectOverrides(p.Object), func(f *codegen.Field) bool {
		return !slices.Contains(p.Fields, f)
	})
}

// TableResolvePart returns what the template of a tableimpl.Resolve of the object o takes
// for all of its fields.
func (d *Data) TableResolvePart(o *codegen.Object) *TablePart {
	return &TablePart{Object: o, Fields: o.Fields, Func: d.TableFunc(o)}
}
