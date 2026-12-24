package runtime

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

type inputResolver struct {
	name          string
	parent, value reflect.Type
	field         tableimpl.InputField[*execution]
}

// InputField binds a setter for a field of Input[P]. V is the decoded
// GraphQL value, which may differ from the field stored on P.
func InputField[P, V any](parent, name string, fn func(context.Context, *P, V) error) Binding {
	return func(b *builder) {
		def := b.e.Schema().Types[parent]
		key := parent + "." + name
		if fn == nil || def == nil || def.Kind != ast.InputObject ||
			def.Fields.ForName(name) == nil {
			panic("runtime: invalid input resolver " + key)
		}
		f := def.Fields.ForName(name)
		if b.inputResolvers == nil {
			b.inputResolvers = make(map[*ast.FieldDefinition]inputResolver)
		}
		if _, ok := b.inputResolvers[f]; ok {
			panic("runtime: duplicate input resolver " + key)
		}
		b.inputResolvers[f] = inputResolver{
			name:   parent,
			parent: reflect.TypeFor[P](),
			value:  reflect.TypeFor[V](),
			field: tableimpl.InputField[*execution]{
				Name: name,
				SetWith: func(ctx context.Context, _ *execution, dst, raw any) error {
					v, ok := raw.(V)
					if !ok && raw != nil {
						return fmt.Errorf("unexpected type %T for %s", raw, key)
					}
					return fn(ctx, dst.(*P), v)
				},
			},
		}
	}
}

// Input registers an input object. Use *T for nullable scalars, or
// graphql.Omittable[*T] to distinguish explicit null from an absent field.
func Input[T any](name string) Binding {
	return inputBinding(name, (*T)(nil))
}

// Keep the binding closure out of each call site in large schemas.
//
//go:noinline
func inputBinding(name string, ptr any) Binding {
	// Resolve the type once in shared code for all input models.
	t := reflect.TypeOf(ptr).Elem()
	return func(b *builder) {
		def := b.e.Schema().Types[name]
		if b.inputs == nil || def == nil || def.Kind != ast.InputObject ||
			(t.Kind() != reflect.Struct && t != reflect.TypeFor[map[string]any]()) {
			panic("runtime: invalid input " + name)
		}
		if b.inputs[name] != nil {
			panic("runtime: duplicate input " + name)
		}
		b.inputs[name] = t
		b.inputDefs = append(b.inputDefs, def)
	}
}

// All input types are registered before checking references between them.
func (b *builder) bindInput(def *ast.Definition, t reflect.Type, goType string) {
	b.checkInputDirectives(def.Directives)
	name := def.Name
	if t.Kind() == reflect.Map {
		b.bindMapInput(def)
		return
	}
	var fields []tableimpl.InputField[*execution]
	var setters map[string]func(reflect.Value, any)
	slots := make([]int, len(def.Fields))
	for i, f := range def.Fields {
		b.checkInputFieldDirectives(name, f)
		if typ := b.fieldType(name, f, t, true); typ != nil {
			if _, ok := b.inputResolvers[f]; ok {
				panic("runtime: @goField type requires a stored field " + name + "." + f.Name)
			}
			slot, goName := b.modelField(name, f, t)
			slots[i] = slot
			fields = append(
				fields,
				tableimpl.InputField[*execution]{Name: f.Name, GoName: goName, Type: typ},
			)
			continue
		}
		want := b.goType(f.Type, true)
		if r, ok := b.inputResolvers[f]; ok {
			if r.parent != t || r.value != want {
				panic("runtime: incompatible input resolver " + name + "." + f.Name)
			}
			fields = append(fields, r.field)

			continue
		}
		slot, goName := b.modelField(name, f, t)
		slots[i] = slot
		got := t.Field(slot).Type
		field := tableimpl.InputField[*execution]{Name: f.Name, GoName: goName}
		if reflect.PointerTo(withoutPointer(got)).
			Implements(reflect.TypeFor[graphql.ContextUnmarshaler]()) ||
			b.ownCodec(f.Type, got) ||
			b.pointerVariant(f.Type, got, want) ||
			(f.Type.Elem != nil && (reflect.PointerTo(got).Implements(reflect.TypeFor[graphql.Unmarshaler]()) || got.Implements(reflect.TypeFor[graphql.Unmarshaler]()))) {
			field.Type = typeOf(got)
			fields = append(fields, field)
			continue
		}
		if got != want {
			if field.In = b.fieldIn(f.Type, got); field.In != nil {
				fields = append(fields, field)
				continue
			}
		}
		switch got {
		case reflect.TypeFor[[]byte]():
			field.GoType = "[]byte"
		case reflect.TypeFor[map[string]any]():
			field.GoType = "map[string]interface{}"
		}
		if goName != "" || field.GoType != "" {
			fields = append(fields, field)
		}
		if got == want {
			continue
		}
		if setters == nil {
			setters = make(map[string]func(reflect.Value, any), len(def.Fields))
		}
		if !f.Type.NonNull && f.Type.Elem == nil {
			if scalarTypes[f.Type.Name()] != nil || (b.auto != nil && b.leaf(f.Type)) {
				if set := graphql.OmittableSetter(got, want); set != nil {
					setters[f.Name] = func(dst reflect.Value, x any) { set(dst.Field(slot).Addr().Interface(), x) }
				}
			}
		}
		if setters[f.Name] == nil {
			panic("runtime: invalid input field " + name + "." + f.Name)
		}
	}
	spec := tableimpl.Input[*execution]{Name: name, Type: t, GoType: goType, Sparse: true}
	if setters != nil {
		// Only mixed inputs need explicit setters for their regular fields.
		for i, f := range def.Fields {
			if setters[f.Name] != nil || b.inputResolvers[f].field.SetWith != nil {
				continue
			}
			slot := slots[i]
			setters[f.Name] = func(dst reflect.Value, x any) {
				if x != nil {
					dst.Field(slot).Set(reflect.ValueOf(x))
				}
			}
		}
		spec.Set = func(dst any, name string, x any) error { setters[name](reflect.ValueOf(dst).Elem(), x); return nil }
	}
	var in tableimpl.Input[*execution]
	in.Init(b.e.tables, spec, fields)
}

// Disambiguate package names in input directive errors in registration order.
// reflect.Type.String alone cannot distinguish two packages named model.
func inputTypeName(t reflect.Type, aliases map[string]string) string {
	if t.PkgPath() == "" {
		return t.String()
	}
	pkg := strings.TrimSuffix(t.String(), "."+t.Name())
	alias := pkg
	for i := 1; ; i++ {
		if path, used := aliases[alias]; !used || path == t.PkgPath() {
			aliases[alias] = t.PkgPath()
			if alias == pkg {
				return t.String()
			}
			return alias + "." + t.Name()
		}
		alias = pkg + strconv.Itoa(i)
	}
}

func (b *builder) bindMapInput(def *ast.Definition) {
	var in tableimpl.Input[*execution]
	in.Init(
		b.e.tables,
		tableimpl.Input[*execution]{
			Name:   def.Name,
			GoType: "map[string]any",
			Zero:   (*map[string]any)(nil),
			IsMap:  true,
			Sparse: true,
			Set: func(dst any, name string, v any) error {
				(*dst.(*map[string]any))[name] = v
				return nil
			},
		},
		nil,
	)
	decode := func(ctx context.Context, ec *execution, v any) (map[string]any, error) {
		res, err := tableimpl.InputValue[*execution, map[string]any](ctx, ec, &in, v)
		return res, graphql.ErrorOnPath(ctx, err)
	}
	b.e.tables.RegisterIn(def.Name+"!", tableimpl.InOf(decode).In)
	b.e.tables.RegisterIn(
		def.Name,
		tableimpl.InOf(func(ctx context.Context, ec *execution, v any) (map[string]any, error) {
			if v == nil {
				return nil, nil
			}
			return decode(ctx, ec, v)
		}).In,
	)
}
