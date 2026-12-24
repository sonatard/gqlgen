package codegen

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/formatter"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/codegen/templates"
)

//go:embed api!.gotpl generated!.gotpl runtime_.gotpl
var runtimeTemplates embed.FS

type runtimeData struct {
	*Data
	SourceNames                    []string
	Groups                         []string
	Group                          string
	Values                         Objects
	ExecutionSDL                   string
	QueryRefs                      []*Field
	Skip                           []string
	Scalars                        map[string]*config.TypeReference
	Casts                          []runtimeCast
	Enums                          map[string]*config.TypeReference
	Hidden, Maps, MapInputs        Objects
	Fields, Names, Orders, Getters []*Field
}

// PrepareRuntime checks the bindings before resolvergen writes any files.
func PrepareRuntime(d *Data) (func(*IncrementalOptions) error, error) {
	r := &runtimeData{Data: d, Scalars: map[string]*config.TypeReference{}}
	c := d.Config
	r.Enums = make(map[string]*config.TypeReference)
	var problems []error
	for _, p := range d.Plugins {
		if _, ok := p.(interface{ MutateSchema(*ast.Schema) error }); !ok {
			continue
		}
		var buf bytes.Buffer
		printer := formatter.NewFormatter(&buf)
		printer.FormatSchema(d.Schema)
		// The formatter omits conventional root names and built-ins. An
		// ordinary type named Subscription must not become a root on reload.
		doc, err := parser.ParseSchema(&ast.Source{Input: buf.String()})
		if err != nil {
			problems = append(
				problems,
				fmt.Errorf("exec.mode: runtime cannot parse schema mutation: %w", err),
			)
			break
		}
		if len(doc.Schema) == 0 {
			buf.WriteString("\nschema {\n")
			roots := []*ast.Definition{d.Schema.Query, d.Schema.Mutation, d.Schema.Subscription}
			for i, op := range []ast.Operation{ast.Query, ast.Mutation, ast.Subscription} {
				if def := roots[i]; def != nil {
					fmt.Fprintf(&buf, "%s: %s\n", op, def.Name)
				}
			}
			buf.WriteString("}\n")
		}
		for _, name := range slices.Sorted(maps.Keys(d.Schema.Types)) {
			def := d.Schema.Types[name]
			if def.BuiltIn && len(def.Directives) > 0 {
				printer.FormatSchemaDocument(&ast.SchemaDocument{Extensions: ast.DefinitionList{
					{Kind: def.Kind, Name: name, Directives: def.Directives},
				}})
			}
		}
		r.ExecutionSDL = buf.String()
		if _, err := gqlparser.LoadSchema(&ast.Source{Input: r.ExecutionSDL}); err != nil {
			problems = append(
				problems,
				fmt.Errorf("exec.mode: runtime cannot replay schema mutation: %w", err),
			)
		}
		break
	}
	for _, name := range slices.Sorted(maps.Keys(c.Directives)) {
		if c.Federation.IsDefined() &&
			(name == "populateFromRepresentations" || name == "entityReference") {
			continue
		}
		if c.Directives[name].Implementation != nil && d.Schema.Directives[name] != nil &&
			!c.Directives[name].SkipRuntime {
			problems = append(
				problems,
				fmt.Errorf("exec.mode: runtime cannot discover static directive @%s", name),
			)
		}
		if !c.Directives[name].SkipRuntime || d.Schema.Directives[name] == nil {
			continue
		}
		switch name {
		case "skip",
			"include",
			"defer",
			"deprecated",
			"specifiedBy",
			"oneOf",
			"goField",
			"goModel",
			"goExtraField",
			"goTag",
			"goEnum",
			"subscriptionContext":
			continue
		}
		r.Skip = append(r.Skip, name)
	}
	for _, key := range slices.Sorted(maps.Keys(d.ReferencedTypes)) {
		t := d.ReferencedTypes[key]
		if t.HasEnumValues() && !t.IsSlice() {
			r.Enums[t.Definition.Name] = t
			continue
		}
	}
	problems = append(problems, r.prepareCodecs()...)
	known := map[string]bool{}
	batched := map[string]bool{}
	values := map[string]bool{}
	mapTypes := map[string]types.Type{}
	for _, o := range slices.Concat(d.Objects, d.Inputs) {
		if o.IsReserved() || c.Federation.IsDefined() && o.Name == "Entity" {
			continue
		}
		if o.HasResolvers() {
			known[o.Name] = true
		}
		for _, f := range o.Fields {
			if f.IsBatch() {
				batched[o.Name] = true
			}
		}
	}
	for _, o := range slices.Concat(d.Objects, d.Inputs) {
		if o.IsReserved() || c.Federation.IsDefined() && o.Name == "Entity" {
			continue
		}
		for _, f := range o.Fields {
			if f.IsReserved() {
				continue
			}
			if f.IsResolver {
				known[f.Type.Name()] = true
			}
			for _, err := range checkRuntimeField(f, batched) {
				problems = append(
					problems,
					fmt.Errorf("exec.mode: runtime: %s.%s: %w", o.Name, f.Name, err),
				)
			}
			if f.TypeReference != nil && f.TypeReference.GO != nil {
				t, typ := f.TypeReference.GO, f.Type
				for typ.Elem != nil {
					list, ok := t.Underlying().(*types.Slice)
					if !ok {
						break
					}
					t, typ = list.Elem(), typ.Elem
				}
				if typ.NonNull && typ.Elem == nil && f.TypeReference.Definition.Kind == ast.Object {
					if _, ok := t.Underlying().(*types.Struct); ok {
						values[typ.Name()] = true
					}
				}
				if _, ok := f.TypeReference.GO.Underlying().(*types.Map); ok {
					mapTypes[f.Type.Name()] = f.TypeReference.GO
				}
			}
			if f.IsBatch() && d.QueryRoot != nil && f.Type.Name() == d.QueryRoot.Name {
				r.QueryRefs = append(r.QueryRefs, f)
			}
			enabled := c.AutobindGetterHaser
			if opt := c.Models[o.Name].Fields[f.Name].AutoBindGetterHaser; opt != nil {
				enabled = *opt
			}
			if enabled && f.GoFieldType == GoFieldMethod && !f.IsResolver && !f.VOkFunc &&
				(f.HasHaser || strings.HasPrefix(f.GoFieldName, "Get")) {
				r.Getters = append(r.Getters, f)
			} else if f.HasHaser ||
				(f.VOkFunc && f.Type.String() != "String") {
				problems = append(problems, fmt.Errorf(
					"exec.mode: runtime cannot discover getter or event signature for %s.%s",
					o.Name,
					f.Name,
				))
			}
			if f.Stream || f.VOkFunc || o.Kind == ast.InputObject && f.IsResolver {
				r.Fields = append(r.Fields, f)
			}
			if f.GoFieldType == GoFieldVariable && !f.IsResolver {
				if _, index, _ := types.LookupFieldOrMethod(
					o.Type,
					true,
					nil,
					f.GoFieldName,
				); len(
					index,
				) > 1 {
					if o.Kind == ast.Object {
						r.Names = append(r.Names, f)
						continue
					}
					problems = append(problems, fmt.Errorf(
						"exec.mode: runtime cannot read promoted field %s.%s (%s)",
						o.Name,
						f.Name,
						f.GoFieldName,
					))
				}
				if c.Models[o.Name].Fields[f.Name].FieldName != "" &&
					f.FieldDefinition.Directives.ForName("goField") == nil {
					r.Names = append(r.Names, f)
				}
			}
			if f.GoFieldType == GoFieldMethod {
				for i, a := range f.Args {
					if i >= len(f.Arguments) || a.Name != f.Arguments[i].Name {
						r.Orders = append(r.Orders, f)
						break
					}
				}
			}
		}
	}
	if len(problems) > 0 {
		compare := func(a, b error) int { return strings.Compare(a.Error(), b.Error()) }
		slices.SortFunc(problems, compare)
		problems = slices.CompactFunc(problems, func(a, b error) bool { return compare(a, b) == 0 })
		return nil, errors.Join(problems...)
	}
	// Discovery follows stored fields and methods transitively. It cannot
	// follow an abstract result to a concrete model.
	for changed := true; changed; {
		changed = false
		for _, o := range d.Objects {
			if !known[o.Name] {
				continue
			}
			for _, f := range o.Fields {
				if !known[f.Type.Name()] {
					known[f.Type.Name()] = true
					changed = true
				}
			}
		}
	}
	for _, o := range d.Objects {
		if o.Root || o.IsReserved() {
			continue
		}
		if _, ok := o.Type.Underlying().(*types.Map); ok {
			m := *o
			if t := mapTypes[o.Name]; t != nil {
				m.Type = t
			}
			r.Maps = append(r.Maps, &m)
		} else if values[o.Name] {
			r.Values = append(r.Values, o)
		} else if !known[o.Name] && len(o.Implements) > 0 {
			r.Hidden = append(r.Hidden, o)
		}
	}
	for _, o := range d.Inputs {
		if _, ok := o.Type.Underlying().(*types.Map); ok {
			r.MapInputs = append(r.MapInputs, o)
		}
	}
	return func(*IncrementalOptions) error { return r.render() }, nil
}

func checkRuntimeField(f *Field, batched map[string]bool) []error {
	var problems []error

	if f.Type.Elem != nil && batched[f.Type.Name()] {
		elem := f.Type
		for elem.Elem != nil {
			elem = elem.Elem
		}
		if !elem.NonNull {
			problems = append(
				problems,
				fmt.Errorf("nullable batch parent %s cannot preserve batch indices", elem.Name()),
			)
		}
	}
	if f.GoFieldType == GoFieldMap && f.Object.Kind == ast.Object {
		switch f.Type.NamedType {
		case "String", "Boolean", "Int", "ID", "Float":
		default:
			problems = append(problems, fmt.Errorf("unsupported map field type %s", f.Type))
		}
	}
	if t := f.TypeReference; t != nil {
		if t.IsOmittable &&
			(!t.Definition.IsLeafType() || f.Type.Elem != nil) {
			problems = append(problems, fmt.Errorf(
				"graphql.Omittable requires a nullable scalar or enum, got %s",
				f.Type,
			))
		}
	}
	return problems
}

func (r *runtimeData) render() error {
	c := r.Config
	written := map[string]bool{}
	render := func(path, t string, data any) error {
		written[filepath.Clean(path)] = true
		if b, err := os.ReadFile(path); err == nil && !hasRuntimeGeneratedHeader(b) {
			return fmt.Errorf(
				"exec.mode: runtime refusing to overwrite non-generated file %s",
				path,
			)
		}
		return templates.Render(
			templates.Options{
				PackageName:     c.Exec.Package,
				Filename:        path,
				Data:            data,
				GeneratedHeader: true,
				Packages:        c.Packages,
				TemplateFS:      runtimeTemplates,
				Template:        t,
				PruneOptions:    c.GetPruneOptions(),
			},
		)
	}
	const root = `{{template "runtimeRoot" .}}`
	const resolvers = `{{template "generated!.gotpl" .}}{{template "modelReferences" .}}`
	if c.Exec.Layout == config.ExecLayoutSingleFile {
		if err := render(c.Exec.Filename, root+resolvers, r); err != nil {
			return err
		}
		return cleanRuntimeFiles(c.Exec.Dir(), written)
	}
	builds := map[string]*Data{}
	if err := addObjects(r.Data, &builds); err != nil {
		return err
	}
	if err := addInputs(r.Data, &builds); err != nil {
		return err
	}
	type part struct {
		*runtimeData
		Sources map[string]AugmentedSource
	}
	parts := map[string]*part{}
	for name, build := range builds {
		parts[name] = &part{&runtimeData{Data: build}, map[string]AugmentedSource{}}
	}
	ensurePart := func(name string) *part {
		if parts[name] == nil {
			parts[name] = &part{&runtimeData{Data: &Data{Config: c}}, map[string]AugmentedSource{}}
		}
		return parts[name]
	}
	for _, s := range r.AugmentedSources {
		src := &ast.Source{Name: s.RelativePath}
		name := filename(&ast.Position{Src: src}, c)
		id := fmt.Sprintf("source_%x", s.RelativePath)
		ensurePart(name).Sources[id] = s
		r.SourceNames = append(r.SourceNames, id)
	}
	r.splitBindings(func(pos *ast.Position) *runtimeData {
		name := filename(pos, c)
		p := ensurePart(name)
		p.Group = fmt.Sprintf("bindings_%x", name)
		return p.runtimeData
	})
	for _, name := range slices.Sorted(maps.Keys(parts)) {
		if group := parts[name].Group; group != "" {
			r.Groups = append(r.Groups, group)
		}
		if name == "root_.generated.go" {
			return fmt.Errorf("exec.mode: runtime schema filename conflicts with %s", name)
		}
		if err := render(
			filepath.Join(c.Exec.DirName, name),
			resolvers+`{{template "runtimeSources" .}}`,
			parts[name],
		); err != nil {
			return err
		}
	}
	if err := render(filepath.Join(c.Exec.DirName, "root_.generated.go"), root, r); err != nil {
		return err
	}
	return cleanRuntimeFiles(c.Exec.Dir(), written)
}

// Keep each exceptional binding with the SDL declaration that requires it.
func (r *runtimeData) splitBindings(at func(*ast.Position) *runtimeData) {
	for _, name := range r.Skip {
		p := at(r.Schema.Directives[name].Position)
		p.Skip = append(p.Skip, name)
	}
	for name, t := range r.Scalars {
		p := at(t.Definition.Position)
		if p.Scalars == nil {
			p.Scalars = map[string]*config.TypeReference{}
		}
		p.Scalars[name] = t
	}
	for _, cast := range r.Casts {
		p := at(cast.Definition.Position)
		p.Casts = append(p.Casts, cast)
	}
	for name, t := range r.Enums {
		p := at(t.Definition.Position)
		if p.Enums == nil {
			p.Enums = make(map[string]*config.TypeReference)
		}
		p.Enums[name] = t
	}
	for _, o := range r.Hidden {
		p := at(o.Position)
		p.Hidden = append(p.Hidden, o)
	}
	for _, o := range r.Values {
		p := at(o.Position)
		p.Values = append(p.Values, o)
	}
	for _, o := range r.Maps {
		p := at(o.Position)
		p.Maps = append(p.Maps, o)
	}
	for _, o := range r.MapInputs {
		p := at(o.Position)
		p.MapInputs = append(p.MapInputs, o)
	}
	for _, f := range r.Fields {
		p := at(f.Position)
		p.Fields = append(p.Fields, f)
	}
	for _, f := range r.Names {
		p := at(f.Position)
		p.Names = append(p.Names, f)
	}
	for _, f := range r.Getters {
		p := at(f.Position)
		p.Getters = append(p.Getters, f)
	}
	for _, f := range r.Orders {
		p := at(f.Position)
		p.Orders = append(p.Orders, f)
	}
	for _, f := range r.QueryRefs {
		p := at(f.Position)
		p.QueryRefs = append(p.QueryRefs, f)
	}
}

func hasRuntimeGeneratedHeader(b []byte) bool {
	return bytes.HasPrefix(b, []byte(templates.GeneratedCodeHeader+"\n")) ||
		bytes.HasPrefix(b, []byte(templates.GeneratedCodeHeader+"\r\n"))
}

// Require both the generator header and an executor-specific marker. Model
// and resolver outputs may share the executor directory.
func cleanRuntimeFiles(dir string, written map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if written[path] || !entry.Type().IsRegular() || !strings.HasSuffix(path, ".go") {
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !hasRuntimeGeneratedHeader(b) {
			continue
		}
		if bytes.Contains(b, []byte("type Config = graphql.Config[ResolverRoot,")) ||
			bytes.Contains(b, []byte(" generated!.gotpl ***")) ||
			bytes.Contains(b, []byte("// gqlgen runtime sources")) {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
	}
	return nil
}

// ModelReferences uses the same per-file objects as the resolver interfaces.
func (r *runtimeData) ModelReferences() []modelReference {
	var refs []modelReference
	for _, o := range slices.Concat(r.Objects, r.Inputs) {
		if o.IsReserved() || o.Type == nil {
			continue
		}
		receiver := o.Type
		switch receiver.Underlying().(type) {
		case *types.Map:
			continue
		case *types.Interface, *types.Pointer:
		default:
			receiver = types.NewPointer(receiver)
		}
		var names []string
		for _, f := range o.Fields {
			if f.IsReserved() || f.IsResolver || (!f.IsVariable() && !f.IsMethod()) {
				continue
			}
			member, _, _ := types.LookupFieldOrMethod(receiver, true, nil, f.GoFieldName)
			if member != nil && member.Exported() && !slices.Contains(names, member.Name()) {
				names = append(names, member.Name())
			}
		}
		if len(names) > 0 {
			refs = append(refs, modelReference{receiver, names})
		}
	}
	return refs
}

type modelReference struct {
	Receiver types.Type
	Names    []string
}
