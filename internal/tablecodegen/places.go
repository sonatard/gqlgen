package tablecodegen

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/99designs/gqlgen/codegen"
)

// The lists of the generated code have a line for everything that the schema has a line for,
// in the same order, also for what they leave out: a type of another kind, the start of an
// extend type, or that of a schema file. Git merges two changes only if a line that neither changes is between them, so
// that the code generated for two changes merges where the changes of the schema do.

// tablePlaces is where the schema declares the types and their extensions.
type tablePlaces struct {
	// types are the types that the sources declare, whether or not the generated code uses
	// them, and the places of their extensions and of the files, in the order of the schema.
	types []*codegen.Object
	// extensions holds the names of the types whose extensions start with the field at the
	// key.
	extensions map[tablePosition]string
}

// tableFileStart is the position of the place of a file, before its first type.
const tableFileStart = -1

// tablePosition identifies a field of the sources.
type tablePosition struct {
	src   *ast.Source
	start int
}

// tablePlaces returns the places of the schema. The objects and inputs in them are those of d.
func (d *Data) tablePlaces() (tablePlaces, error) {
	places := tablePlaces{extensions: map[tablePosition]string{}}
	seen := map[string]bool{}
	for _, o := range slices.Concat(d.Objects, d.Inputs) {
		seen[o.Name] = true
		places.types = append(places.types, o)
	}
	add := func(def *ast.Definition) {
		if !seen[def.Name] {
			seen[def.Name] = true
			places.types = append(places.types, &codegen.Object{Definition: def})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(d.Interfaces)) {
		add(d.Interfaces[name].Definition)
	}
	for _, key := range slices.Sorted(maps.Keys(d.ReferencedTypes)) {
		def := d.ReferencedTypes[key].Definition
		if def != nil && len(d.tableSelfMarshalers(def.Name)) > 0 {
			add(def)
		}
	}
	if d.Config == nil || d.Config.Schema == nil {
		return places, nil
	}
	sources := slices.DeleteFunc(slices.Clone(d.Config.Sources), func(src *ast.Source) bool {
		return src.BuiltIn
	})
	for _, name := range slices.Sorted(maps.Keys(d.Config.Schema.Types)) {
		def := d.Config.Schema.Types[name]
		if def.Position != nil && slices.Contains(sources, def.Position.Src) {
			// The runtime builds the types of introspection, which no source declares.
			add(def)
		}
	}
	doc, err := parser.ParseSchemas(sources...)
	if err != nil {
		return places, fmt.Errorf("table mode: parsing the schema: %w", err)
	}
	for _, src := range sources {
		places.types = append(places.types, &codegen.Object{Definition: &ast.Definition{
			Name:     filepath.Base(src.Name),
			Position: &ast.Position{Src: src, Start: tableFileStart},
		}})
	}
	for _, ext := range doc.Extensions {
		places.types = append(places.types, &codegen.Object{Definition: &ast.Definition{
			Name:     tableExtension(ext.Name),
			Position: ext.Position,
		}})
		if len(ext.Fields) > 0 {
			p := ext.Fields[0].Position
			places.extensions[tablePosition{p.Src, p.Start}] = ext.Name
		}
	}
	slices.SortStableFunc(places.types, d.schemaOrder())
	return places, nil
}

// tableExtension is the name of the place of an extension of the type called name, which is
// not a name of GraphQL.
func tableExtension(name string) string { return "extend " + name }

// TableIsPlace reports whether o is not a type but a place that tablePlaces added: the start of
// an extension or of a file.
func (d *Data) TableIsPlace(o *codegen.Object) bool { return o.Kind == "" }

// tableIsFile reports whether o is the place of a file.
func tableIsFile(o *codegen.Object) bool {
	return o.Position != nil && o.Position.Start == tableFileStart
}

// TableHasFields reports whether o is an object or an input, whose fields may have resolvers.
func (d *Data) TableHasFields(o *codegen.Object) bool {
	return o.Kind == ast.Object || o.Kind == ast.InputObject
}

// TableTypes returns the types of the schema and the places of tablePlaces, in its order.
func (d *Data) TableTypes() []*codegen.Object {
	return d.info.places.types
}

// TableDeclarations returns those of TableTypes that the generated file declares. The file of a
// schema file needs no place for it.
func (d *Data) TableDeclarations() []*codegen.Object {
	if d.file == "" {
		return d.TableTypes()
	}
	return slices.DeleteFunc(slices.Clone(d.TableTypes()), func(o *codegen.Object) bool {
		return tableIsFile(o) || filename(o.Position, d.Config) != d.file
	})
}

// TableWithExtensions returns o with a field for each place in its fields where an extension
// starts, which the lists of the fields leave out as they do others. See tableIsPlace.
func (d *Data) TableWithExtensions(o *codegen.Object) *codegen.Object {
	fields := d.withExtensions(o.Fields)
	if len(fields) == len(o.Fields) {
		return o
	}
	c := *o
	c.Fields = fields
	return &c
}

func (d *Data) withExtensions(fields []*codegen.Field) []*codegen.Field {
	res := make([]*codegen.Field, 0, len(fields))
	for _, f := range fields {
		if p := f.Position; p != nil && f.Object != nil {
			if name := d.info.places.extensions[tablePosition{p.Src, p.Start}]; name != "" {
				res = append(res, &codegen.Field{
					FieldDefinition: &ast.FieldDefinition{Name: tableExtension(name), Position: p},
					Object:          f.Object,
				})
			}
		}
		res = append(res, f)
	}
	return res
}

// tableIsPlace reports whether f is not a field but a place that withExtensions added.
func tableIsPlace(f *codegen.Field) bool { return f.Type == nil }
