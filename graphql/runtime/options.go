package runtime

import (
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql/runtime/internal/directives"
	"github.com/99designs/gqlgen/graphql/runtime/internal/names"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

// WorkerLimit bounds the goroutines that marshal the elements of each list,
// matching gqlgen's exec.worker_limit. Zero means no limit.
func WorkerLimit(n uint) Binding {
	return func(b *builder) {
		if uint64(n) > math.MaxInt64 {
			panic("runtime: worker limit out of range")
		}
		b.e.tables.WorkerLimit = int64(n)
	}
}

// OmitPanicHandler lets panics in resolvers and marshalers reach the caller,
// matching gqlgen's omit_panic_handler. A panic in a field or list element
// that runs in its own goroutine ends the process.
func OmitPanicHandler() Binding {
	return func(b *builder) { b.e.tables.OmitPanicHandler = true }
}

// SkipDirective accepts a directive that has no runtime behavior, matching
// gqlgen's skip_runtime. The linker ignores every use of it in the SDL. Use
// MissingDirective when requests must fail until it is implemented.
func SkipDirective(name string) Binding {
	return func(b *builder) {
		// The linker reads these two, so ignoring them would hide mistakes.
		if directives.Linked(name) || b.e.Schema().Directives[name] == nil || b.directives[name] {
			panic("runtime: invalid directive @" + name)
		}
		b.directives[name] = true
	}
}

// StructTag matches GraphQL fields to the values of a struct tag before the
// names of the Go fields, matching gqlgen's struct_tag. It applies to Object
// and Input models. Argument structs always match by name.
func StructTag(key string) Binding {
	return func(b *builder) {
		if key == "" || b.structTag != "" {
			panic("runtime: invalid struct tag " + key)
		}
		b.structTag = key
	}
}

// FieldName reads or stores a field of an Object or Input in the Go field
// named goName, matching fieldName in gqlgen's models configuration. It takes
// precedence over @goField(name:) in the SDL.
func FieldName(parent, name, goName string) Binding {
	return func(b *builder) {
		key := parent + "." + name
		def := b.e.Schema().Types[parent]
		if goName == "" || def == nil || def.Fields.ForName(name) == nil ||
			b.fieldNames[key] != nil {
			panic("runtime: invalid field name for " + key)
		}
		if b.fieldNames == nil {
			b.fieldNames = make(map[string]*fieldName)
		}
		b.fieldNames[key] = &fieldName{name: goName}
	}
}

type fieldName struct {
	name string
	used bool
}

// modelField finds the Go field that stores f. The second result names it
// for the tables when they cannot find it from the GraphQL name alone.
func (b *builder) modelField(
	parent string,
	f *ast.FieldDefinition,
	model reflect.Type,
) (int, string) {
	name := f.Name
	if g, ok := directives.ParseGoField(
		f.Directives.ForName("goField"),
	); ok && g.Name != "" &&
		!b.directives["goField"] {
		name = g.Name
	}
	if configured := b.fieldNames[parent+"."+f.Name]; configured != nil {
		configured.used = true
		name = configured.name
	}
	slot := lookupField(model, name, b.structTag)
	goName := model.Field(slot).Name
	if b.structTag == "" && strings.EqualFold(goName, f.Name) {
		return slot, ""
	}
	return slot, goName
}

func (b *builder) checkFieldNames() {
	for _, key := range slices.Sorted(maps.Keys(b.fieldNames)) {
		if !b.fieldNames[key].used {
			panic("runtime: FieldName requires a stored field " + key)
		}
	}
}

func fieldIndex(t reflect.Type, name string) int { return lookupField(t, name, "") }

func lookupField(t reflect.Type, name, tag string) int {
	slot := names.Find(t.NumField(), func(i int) names.Field {
		f := t.Field(i)
		return names.Field{
			Name:     f.Name,
			Tag:      string(f.Tag),
			Exported: f.IsExported(),
			Embedded: f.Anonymous,
		}
	}, name, tag)
	switch slot {
	case names.Ambiguous:
		panic("runtime: ambiguous field " + name)
	case names.Missing:
		panic("runtime: missing field " + name + " on " + t.String())
	}
	return slot
}

// objectList describes a list of non-null objects with the schema's limits.
func objectList(s *tableimpl.Schema[*execution], nullable bool) tableimpl.ListOptions {
	return tableimpl.ListOptions{
		Nullable: nullable, ElemNonNull: true,
		WorkerLimit: s.WorkerLimit, OmitPanicHandler: s.OmitPanicHandler,
	}
}
