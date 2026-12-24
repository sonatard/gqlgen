package tablecodegen

import (
	"slices"
	"strings"
	"unicode"

	"github.com/99designs/gqlgen/codegen"
	"github.com/99designs/gqlgen/codegen/config"
)

// TablePart holds the fields of an object that one schema file declares: the file that
// declares the type, or one that adds fields to it with extend type, as several often do to
// the query type. In the follow-schema layout the file generated for the schema file
// resolves them, so that a field added to one file leaves the code of the others as it is.
type TablePart struct {
	Object *codegen.Object
	Fields []*codegen.Field
	// Func is the name of the generated tableimpl.Resolve of the part.
	Func string
}

// tableSplit reports whether the files of the schema files that extend o resolve the fields
// that they add. See tableParts.
func (d *Data) tableSplit(o *codegen.Object) bool {
	return d.Config.Exec.Layout == config.ExecLayoutFollowSchema && d.TableObjectSparse(o)
}

// tableFieldFile returns the name of the generated file of the schema file that declares
// the field f of o: that of o for the fields that no file declares, such as __schema.
func (d *Data) tableFieldFile(o *codegen.Object, f *codegen.Field) string {
	if f.IsReserved() || f.Position == nil || f.Position.Src == nil || f.Position.Src.BuiltIn {
		return filename(o.Position, d.Config)
	}
	return filename(f.Position, d.Config)
}

// tableParts returns the parts that extend type adds to the objects, by the generated file
// that holds them. TableOwnPart returns the other part of an object.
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
			if file == filename(o.Position, d.Config) {
				continue
			}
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

// TableOwnPart returns the part of o that the generated file of o resolves: the fields that
// no part of tableParts does.
func (d *Data) TableOwnPart(o *codegen.Object) *TablePart {
	p := &TablePart{Object: o, Fields: o.Fields, Func: d.TableFunc(o)}
	if d.tableSplit(o) {
		file := filename(o.Position, d.Config)
		p.Fields = slices.DeleteFunc(slices.Clone(p.Fields), func(f *codegen.Field) bool {
			return d.tableFieldFile(o, f) != file
		})
	}
	return p
}

// TableSwitchFields returns the fields of p that its generated tableimpl.Resolve resolves.
func (d *Data) TableSwitchFields(p *TablePart) []*codegen.Field {
	return slices.DeleteFunc(slices.Clone(p.Fields), func(f *codegen.Field) bool {
		return d.TableCase(f) == ""
	})
}

// TableLinkFields returns the fields of p that the runtime reads. See TableLinkField.
func (d *Data) TableLinkFields(p *TablePart) []*codegen.Field {
	return slices.DeleteFunc(slices.Clone(p.Fields), func(f *codegen.Field) bool {
		return !d.TableLinkField(f)
	})
}

// TablePartResolver returns the name of the tableimpl.Resolve of p, or nil when it has none.
func (d *Data) TablePartResolver(p *TablePart) string {
	if len(d.TableSwitchFields(p)) == 0 {
		return "nil"
	}
	return p.Func
}

// TablePartEntries returns the fields of p that need an entry: those that its Resolve
// resolves, whose entry has their Case, and the others that the runtime cannot derive from
// the schema.
func (d *Data) TablePartEntries(p *TablePart) []*codegen.Field {
	return slices.DeleteFunc(slices.Clone(p.Fields), func(f *codegen.Field) bool {
		return !d.TableHasEntry(f)
	})
}

// TableHasEntry reports whether TablePartEntries returns f.
func (d *Data) TableHasEntry(f *codegen.Field) bool {
	return !d.TableLinkField(f) || d.tableNeedsEntry(f)
}

// TableCase returns the name of the constant that the generated tableimpl.Resolve of the
// object of f knows f by, or "" when no Resolve resolves f. No name of a GraphQL type or
// field has the letter between them, so no other field has the same constant.
func (d *Data) TableCase(f *codegen.Field) string {
	if d.TableBatch(f) || d.TableLinkField(f) {
		return ""
	}
	return "_" + f.Object.Name + "ᚐ" + f.Name
}
