package codegen

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"go/types"
	"maps"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/99designs/gqlgen/codegen/config"
)

// runtimeSlots is the number of places that a list has for the schema files, or for the
// elements that they add to it. Two branches that add a file each conflict only when both
// files are at the same place with none between them: at most about one pair in 32, and
// fewer the more files there are. Each place costs a line in each list.
const runtimeSlots = 32

// runtimeSlot is a place of a list. The generated code has a line with its name, whatever
// the place holds, which keeps what two branches add to the places around it apart.
type runtimeSlot[T any] struct {
	Name  string
	Items []T
}

// runtimeSlotsOf puts the items in slots by a hash of their names. The names themselves
// would put order_create.graphql and order_delete.graphql, which two branches add, next to
// each other.
func runtimeSlotsOf[T any](items []T, name func(T) string) []runtimeSlot[T] {
	type hashed struct {
		item T
		hash [sha256.Size]byte
	}
	list := make([]hashed, len(items))
	for i, item := range items {
		list[i] = hashed{item, sha256.Sum256([]byte(name(item)))}
	}
	// Stable, for the items of the same name, such as the fields of a file.
	slices.SortStableFunc(list, func(a, b hashed) int {
		return bytes.Compare(a.hash[:], b.hash[:])
	})
	slots := make([]runtimeSlot[T], runtimeSlots)
	for i := range slots {
		slots[i].Name = fmt.Sprintf("slot %02d", i)
	}
	for _, h := range list {
		slot := &slots[int(h.hash[0])*runtimeSlots/256]
		slot.Items = append(slot.Items, h.item)
	}
	return slots
}

// runtimeFile holds what the generated code has for one schema file. Its declarations are
// all that the file has, in its order: a list has a line also for those that it leaves out.
type runtimeFile struct {
	AugmentedSource
	// ID is the name of the variable of the source, and Run its runtime.SchemaSource.Run.
	ID           string
	Run          int
	Declarations []*runtimeDeclaration

	source *ast.Source
}

// runtimeGroup is a function that holds the bindings of a generated file.
type runtimeGroup struct {
	Name string
	// path is that of the first schema file, which puts the group in the slot of the file.
	path string
}

// runtimeDeclaration holds a type, an extension of one or a directive, and its bindings.
type runtimeDeclaration struct {
	// Object is the type if it is an object or an input that the file declares.
	Object                        *Object
	Name                          string
	Skip                          bool
	Scalar, Enum                  *config.TypeReference
	Casts                         []runtimeCast
	Hidden, Value, Map, MapInput  *Object
	Fields                        []*runtimeFieldBindings
	start                         int
	optional, hasBindingsOfFields bool
}

// runtimeFieldBindings holds the bindings of a field, if any.
type runtimeFieldBindings struct {
	*Field
	QueryRef, Bound, Getter, Rename, Order bool
}

func (d *runtimeDeclaration) empty() bool {
	return !d.Skip && d.Scalar == nil && d.Enum == nil && len(d.Casts) == 0 &&
		d.Hidden == nil && d.Value == nil && d.Map == nil && d.MapInput == nil &&
		!d.hasBindingsOfFields
}

// layOut groups the generated code by schema file.
func (r *runtimeData) layOut() error {
	if len(r.AugmentedSources) != len(r.Config.Sources) {
		return errors.New("exec.mode: runtime: the sources changed during the generation")
	}
	bySource := map[*ast.Source]*runtimeFile{}
	for i, src := range r.Config.Sources {
		s := r.AugmentedSources[i]
		f := &runtimeFile{
			AugmentedSource: s,
			ID:              fmt.Sprintf("source_%x", s.RelativePath),
			source:          src,
		}
		if i > 0 {
			f.Run = r.Files[i-1].Run
			if compareSchemaPaths(r.Files[i-1].RelativePath, s.RelativePath) > 0 {
				f.Run++
			}
		}
		bySource[src] = f
		r.Files = append(r.Files, f)
	}
	at := func(p *ast.Position) *runtimeFile {
		var src *ast.Source
		if p != nil {
			src = p.Src
		}
		if bySource[src] == nil {
			// Such as a type that a plugin adds to the schema.
			bySource[src] = &runtimeFile{source: src}
			if src != nil {
				bySource[src].RelativePath = src.Name
			}
			r.Files = append(r.Files, bySource[src])
		}
		return bySource[src]
	}

	return r.addDeclarations(at)
}

func (r *runtimeData) addDeclarations(at func(*ast.Position) *runtimeFile) error {
	type key struct {
		file *runtimeFile
		name string
	}
	declarations := map[key]*runtimeDeclaration{}
	declare := func(name string, p *ast.Position) *runtimeDeclaration {
		k := key{at(p), name}
		d := declarations[k]
		if d == nil {
			d = &runtimeDeclaration{Name: name, start: positionStart(p)}
			declarations[k] = d
			k.file.Declarations = append(k.file.Declarations, d)
		}
		return d
	}

	for _, name := range slices.Sorted(maps.Keys(r.Schema.Types)) {
		if !strings.HasPrefix(name, "__") {
			declare(name, r.Schema.Types[name].Position)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.Schema.Directives)) {
		d := declare("@"+name, r.Schema.Directives[name].Position)
		d.Skip = slices.Contains(r.Skip, name)
		p := r.Schema.Directives[name].Position
		d.optional = p != nil && p.Src != nil && p.Src.BuiltIn
	}
	for name, t := range r.Scalars {
		declare(name, t.Definition.Position).Scalar = t
	}
	for _, c := range r.Casts {
		d := declare(c.Definition.Name, c.Definition.Position)
		d.Casts = append(d.Casts, c)
	}
	for name, t := range r.Enums {
		declare(name, t.Definition.Position).Enum = t
	}
	for _, o := range r.Hidden {
		declare(o.Name, o.Position).Hidden = o
	}
	for _, o := range r.Values {
		declare(o.Name, o.Position).Value = o
	}
	for _, o := range r.Maps {
		declare(o.Name, o.Position).Map = o
	}
	for _, o := range r.MapInputs {
		declare(o.Name, o.Position).MapInput = o
	}

	// The fields of an extension are bound with it, next to what the file has around it.
	extensions, err := runtimeExtensions(r.Config.Sources)
	if err != nil {
		return err
	}
	extensionOf := map[runtimePosition]*runtimeDeclaration{}
	r.extensions = map[runtimePosition]string{}
	for _, ext := range extensions {
		d := &runtimeDeclaration{Name: "extend " + ext.Name, start: ext.Position.Start}
		f := at(ext.Position)
		f.Declarations = append(f.Declarations, d)
		for i, field := range ext.Fields {
			p := runtimePositionOf(field.Position)
			extensionOf[p] = d
			if i == 0 {
				r.extensions[p] = d.Name
			}
		}
	}

	queryRefs, bound := runtimeSet(r.QueryRefs), runtimeSet(r.Fields)
	getters, names, orders := runtimeSet(r.Getters), runtimeSet(r.Names), runtimeSet(r.Orders)
	for _, o := range slices.Concat(r.Objects, r.Inputs) {
		if o.IsReserved() {
			continue
		}
		declare(o.Name, o.Position).Object = o
		for _, f := range o.Fields {
			if f.IsReserved() {
				continue
			}
			d := extensionOf[runtimePositionOf(f.Position)]
			if d == nil {
				d = declare(o.Name, f.Position)
			}
			b := &runtimeFieldBindings{
				Field:    f,
				QueryRef: queryRefs[f],
				Bound:    bound[f],
				Getter:   getters[f],
				Rename:   names[f],
				Order:    orders[f],
			}
			d.Fields = append(d.Fields, b)
			if b.QueryRef || b.Bound || b.Getter || b.Rename || b.Order {
				d.hasBindingsOfFields = true
			}
		}
	}

	for _, f := range r.Files {
		f.Declarations = slices.DeleteFunc(f.Declarations, func(d *runtimeDeclaration) bool {
			return d.optional && d.empty()
		})
		for _, d := range f.Declarations {
			if !d.hasBindingsOfFields {
				d.Fields = nil
			}
		}
		slices.SortFunc(f.Declarations, func(a, b *runtimeDeclaration) int {
			return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.Name, b.Name))
		})
	}
	return nil
}

// runtimePosition identifies a field of the sources.
type runtimePosition struct {
	src   *ast.Source
	start int
}

func runtimePositionOf(p *ast.Position) runtimePosition {
	if p == nil {
		return runtimePosition{}
	}
	return runtimePosition{p.Src, p.Start}
}

// runtimeExtensions returns the extensions of types in the sources, which the schema has
// merged into the types.
func runtimeExtensions(sources []*ast.Source) (ast.DefinitionList, error) {
	doc, err := parser.ParseSchemas(slices.DeleteFunc(
		slices.Clone(sources),
		func(src *ast.Source) bool { return src.BuiltIn },
	)...)
	if err != nil {
		return nil, fmt.Errorf("exec.mode: runtime: parsing the schema: %w", err)
	}
	return doc.Extensions, nil
}

func runtimeSet(fields []*Field) map[*Field]bool {
	set := make(map[*Field]bool, len(fields))
	for _, f := range fields {
		set[f] = true
	}
	return set
}

func positionStart(p *ast.Position) int {
	if p == nil {
		return -1
	}
	return p.Start
}

// compareSchemaPaths compares the paths of two schema files as graphql/runtime.SortSources
// does: by their elements, the order in which gqlgen finds the files.
func compareSchemaPaths(a, b string) int {
	return slices.Compare(strings.Split(a, "/"), strings.Split(b, "/"))
}

// FileSlots returns the files in slots, or in one without a name when the generated file
// holds only what is for files of its name.
func (r *runtimeData) FileSlots() []runtimeSlot[*runtimeFile] {
	name := func(f *runtimeFile) string { return f.RelativePath }
	if r.Split {
		files := slices.Clone(r.Files)
		slices.SortStableFunc(files, func(a, b *runtimeFile) int {
			return cmp.Compare(name(a), name(b))
		})
		return []runtimeSlot[*runtimeFile]{{Items: files}}
	}
	return runtimeSlotsOf(r.Files, name)
}

// PartSlots returns the functions that hold the bindings of the generated files, in slots.
func (r *runtimeData) PartSlots() []runtimeSlot[runtimeGroup] {
	return runtimeSlotsOf(r.Groups, func(group runtimeGroup) string { return group.path })
}

// DirectiveSlots returns the directives of the DirectiveRoot, in slots by file.
func (r *runtimeData) DirectiveSlots() []runtimeSlot[*Directive] {
	directives := slices.SortedFunc(maps.Values(r.UserDirectives()), func(a, b *Directive) int {
		return cmp.Or(
			cmp.Compare(positionStart(a.Position), positionStart(b.Position)),
			cmp.Compare(a.Name, b.Name),
		)
	})
	paths := r.sourcePaths()
	return runtimeSlotsOf(directives, func(d *Directive) string { return paths.of(d.Position) })
}

// FieldSlots returns fields of o. Many files usually add fields to an operation root, so
// its fields are in slots by file; those of another type are in one slot without a name. A
// field without an Object is not one, but the place where an extension starts.
func (r *runtimeData) FieldSlots(o *Object) []runtimeSlot[*Field] {
	fields := make([]*Field, 0, len(o.Fields))
	for _, f := range o.Fields {
		if f.IsReserved() {
			continue
		}
		if name := r.extensions[runtimePositionOf(f.Position)]; name != "" {
			// Keep the last field of the type apart from the first of its extension.
			fields = append(fields, &Field{
				FieldDefinition: &ast.FieldDefinition{Name: name, Position: f.Position},
			})
		}
		fields = append(fields, f)
	}
	if !o.Root {
		return []runtimeSlot[*Field]{{Items: fields}}
	}
	paths := r.sourcePaths()
	return runtimeSlotsOf(fields, func(f *Field) string { return paths.of(f.Position) })
}

// sourcePaths holds the relative paths of the schema files.
type sourcePaths map[*ast.Source]string

func (r *runtimeData) sourcePaths() sourcePaths {
	paths := sourcePaths{}
	for i, src := range r.Config.Sources {
		paths[src] = r.AugmentedSources[i].RelativePath
	}
	return paths
}

func (s sourcePaths) of(p *ast.Position) string {
	if p == nil {
		return ""
	}
	return s[p.Src]
}

// ComplexitySlots is FieldSlots without the fields whose Go name another field of o has.
func (r *runtimeData) ComplexitySlots(o *Object) []runtimeSlot[*Field] {
	unique := *o
	seen := map[string]bool{}
	unique.Fields = slices.DeleteFunc(slices.Clone(o.Fields), func(f *Field) bool {
		duplicate := seen[f.GoFieldName]
		seen[f.GoFieldName] = true
		return duplicate
	})
	return r.FieldSlots(&unique)
}

// ModelReference returns the fields and methods of the model of o that the runtime reads
// by name, or nil if o is nil or has no such model.
func (r *runtimeData) ModelReference(o *Object) *modelReference {
	if o == nil || o.Type == nil {
		return nil
	}
	receiver := o.Type
	switch receiver.Underlying().(type) {
	case *types.Map:
		return nil
	case *types.Interface, *types.Pointer:
	default:
		receiver = types.NewPointer(receiver)
	}
	members := map[*Field]string{}
	seen := map[string]bool{}
	for _, f := range o.Fields {
		if f.IsReserved() || f.IsResolver || (!f.IsVariable() && !f.IsMethod()) {
			continue
		}
		member, _, _ := types.LookupFieldOrMethod(receiver, true, nil, f.GoFieldName)
		if member != nil && member.Exported() && !seen[member.Name()] {
			seen[member.Name()] = true
			members[f] = member.Name()
		}
	}
	return &modelReference{Receiver: receiver, Slots: r.FieldSlots(o), Members: members}
}

type modelReference struct {
	Receiver types.Type
	Slots    []runtimeSlot[*Field]
	// Members holds the name of the member that a field reads, if it reads one.
	Members map[*Field]string
}
