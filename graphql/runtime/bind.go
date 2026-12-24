package runtime

import (
	"context"
	"reflect"
	"slices"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime/internal/directives"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

type builder struct {
	auto           *autoBindings
	pendingFields  []pendingField
	bindingCount   int
	batchRefs      map[string]bool
	eventContext   bool
	federated      bool
	structTag      string
	fieldNames     map[string]*fieldName
	rootFields     map[*ast.Definition]map[string]*ast.FieldDefinition
	complexity     any
	multi          map[string]multiResolver
	values         map[string]func(*tableimpl.Schema[*execution], *tableimpl.Object[*execution], bool)
	validation     *ast.Schema
	inputResolvers map[*ast.FieldDefinition]inputResolver
	entities       map[string]entityResolver
	e              *executable
	inputs         map[string]reflect.Type
	abstract       map[string]reflect.Type
	scalars        map[string]reflect.Type
	scalarFuncs    map[string]*scalarCodecs
	directives     map[string]bool
	inputDefs      []*ast.Definition
	pending        []func(*builder)
	batch          map[string]func(*tableimpl.Schema[*execution], *tableimpl.Object[*execution])
	objects        map[string]any
	fields         map[string][]tableimpl.Field[*execution]
}

// A pendingField reports its name during discovery and links when names is nil.
// Keep ordinary pending work separate so it can only run during linking.
type pendingField func(b *builder, names map[string]bool)

func (b *builder) deferField(field pendingField) {
	if b.pendingFields == nil {
		b.pendingFields = make([]pendingField, 0, b.bindingCount)
	}
	b.pendingFields = append(b.pendingFields, field)
}

// Binding registers a model or a typed field resolver during schema construction.
type Binding func(*builder)

// Object binds a nested GraphQL object to a Go struct accessed through *T.
func Object[T any](name string) Binding {
	return objectBinding(name, (**T)(nil))
}

// Keep the binding closure out of each call site in large schemas.
//
//go:noinline
func objectBinding(name string, zero any) Binding {
	return func(b *builder) {
		if b.objects[name] != nil {
			panic("runtime: duplicate object " + name)
		}
		b.objects[name] = zero
	}
}

var scalarTypes = map[string]reflect.Type{
	"String":  reflect.TypeFor[string](),
	"ID":      reflect.TypeFor[string](),
	"Int":     reflect.TypeFor[int](),
	"Boolean": reflect.TypeFor[bool](),
	"Float":   reflect.TypeFor[float64](),
}

// Field binds a field with one required scalar argument to a typed resolver.
func Field[P, A, R any](parent, name string, fn func(context.Context, *P, A) (R, error)) Binding {
	return scalarField(parent, name, fn, false)
}

// Method binds a model method with one required scalar argument and result.
// Middleware sees IsMethod set and IsResolver clear.
func Method[P, A, R any](parent, name string, fn func(*P, A) R) Binding {
	if fn == nil {
		panic("runtime: invalid method " + parent + "." + name)
	}
	return scalarField(
		parent,
		name,
		func(_ context.Context, p *P, a A) (R, error) { return fn(p, a), nil },
		true,
	)
}

func scalarField[P, A, R any](
	parent, name string,
	fn func(context.Context, *P, A) (R, error),
	method bool,
) Binding {
	return func(b *builder) {
		def := b.e.Schema().Types[parent]
		if def == nil || fn == nil {
			panic("runtime: invalid resolver " + parent + "." + name)
		}
		f := def.Fields.ForName(name)
		if f == nil || len(f.Arguments) != 1 ||
			b.e.Schema().Types[f.Arguments[0].Type.Name()].Kind != ast.Scalar {
			panic("runtime: expected one scalar argument for " + parent + "." + name)
		}
		a := f.Arguments[0]
		// Scalar bindings may follow the model and its fields.
		b.pending = append(b.pending, func(b *builder) {
			if !f.Type.NonNull || f.Type.Elem != nil ||
				b.e.Schema().Types[f.Type.Name()].Kind != ast.Scalar ||
				b.goType(f.Type, false) != reflect.TypeFor[R]() {
				panic(
					"runtime: expected a matching non-null scalar result for " + parent + "." + name,
				)
			}
			if !a.Type.NonNull || a.Type.Elem != nil ||
				b.goType(a.Type, true) != reflect.TypeFor[A]() {
				panic("runtime: incompatible argument " + a.Name)
			}
		})
		arg := a.Name
		if _, ok := b.objects[parent].(**P); !ok {
			panic("runtime: register matching parent before field " + parent + "." + name)
		}
		for _, prev := range b.fields[parent] {
			if prev.Name == name {
				panic("runtime: duplicate field " + name)
			}
		}
		b.fields[parent] = append(b.fields[parent], tableimpl.Field[*execution]{
			Name:       name,
			IsResolver: !method,
			IsMethod:   method,
			Resolve: func(ctx context.Context, _ *execution, obj any, _ int, args map[string]any) (any, error) {
				return fn(ctx, obj.(*P), args[arg].(A))
			},
		})
	}
}

// StoredField explicitly serves a model field independently of its arguments.
//
// Keep the binding closure out of each call site in large schemas.
//
//go:noinline
func StoredField(parent, name string) Binding {
	return func(b *builder) {
		def := b.e.Schema().Types[parent]
		if b.objects[parent] == nil || def == nil {
			panic("runtime: register object before stored field " + parent + "." + name)
		}
		f := def.Fields.ForName(name)
		if f == nil || len(f.Arguments) == 0 {
			panic("runtime: expected field with arguments " + parent + "." + name)
		}
		for _, prev := range b.fields[parent] {
			if prev.Name == name {
				panic("runtime: duplicate field " + name)
			}
		}
		b.fields[parent] = append(b.fields[parent], tableimpl.Field[*execution]{Name: name})
	}
}

// objectField finds the Go field that stores f, and tells the tables its name when they
// cannot find it from the GraphQL name alone.
func (b *builder) objectField(
	parent string,
	f *ast.FieldDefinition,
	model reflect.Type,
) reflect.Type {
	if configured := b.fieldNames[parent+"."+f.Name]; configured != nil {
		if sf, ok := model.FieldByName(
			configured.name,
		); ok && sf.IsExported() &&
			len(sf.Index) > 1 {
			configured.used = true
			b.setGoName(parent, f.Name, sf.Name)
			return sf.Type
		}
	}
	slot, goName := b.modelField(parent, f, model)
	if goName != "" {
		b.setGoName(parent, f.Name, goName)
	}
	return model.Field(slot).Type
}

func (b *builder) setGoName(parent, name, goName string) {
	if b.e.tables.GoNames == nil {
		b.e.tables.GoNames = make(map[string]string)
	}
	b.e.tables.GoNames[parent+"."+name] = goName
}

func (b *builder) linkObjects() {
	for name, zero := range b.objects {
		def := b.e.Schema().Types[name]
		t := reflect.TypeOf(zero).Elem().Elem()
		if def == nil || def.Kind != ast.Object || t.Kind() != reflect.Struct {
			panic("runtime: invalid object " + name)
		}
		if b.entities[name] == nil && b.multi[name] == nil {
			for _, d := range def.Directives {
				if b.entities != nil && d.Name == "key" && len(resolvableKeys(def)) == 0 {
					continue
				}
				if !b.directives[d.Name] {
					panic("runtime: missing object directive @" + d.Name)
				}
			}
		}
		overrides := b.fields[name]
		for _, f := range def.Fields {
			for _, arg := range f.Arguments {
				b.checkInputDirectives(arg.Directives)
			}
			b.checkDirectives(def.Name, f)
			bound := slices.IndexFunc(
				overrides,
				func(o tableimpl.Field[*execution]) bool { return o.Name == f.Name },
			)
			if g, ok := directives.ParseGoField(
				f.Directives.ForName("goField"),
			); ok && (g.Batch || g.ForceResolver) && bound >= 0 &&
				(overrides[bound].Resolve != nil || overrides[bound].ResolveBatch != nil) {
				// The binding already checked its result against the type.
				continue
			}
			if typ := b.fieldType(name, f, t, false); typ != nil {
				if bound >= 0 {
					panic("runtime: @goField type requires a stored field " + name + "." + f.Name)
				}
				b.objectField(name, f, t)
				overrides = append(
					overrides,
					tableimpl.Field[*execution]{Name: f.Name, Type: typ},
				)
				continue
			}
			if bound < 0 && len(f.Arguments) > 0 {
				panic("runtime: missing resolver " + name + "." + f.Name)
			}
			if bound >= 0 &&
				(overrides[bound].Resolve != nil || overrides[bound].ResolveBatch != nil) {
				continue
			}
			got := b.objectField(name, f, t)
			field := tableimpl.Field[*execution]{Name: f.Name}
			if bound >= 0 && overrides[bound].Out != nil {
				continue
			}
			switch {
			case got.Kind() == reflect.Struct && b.objects[f.Type.NamedType] != nil && reflect.TypeOf(b.objects[f.Type.NamedType]).Elem().Elem() == got && b.goType(f.Type, false) != got:
				field.Type = typeOf(got)
			case f.Type.Elem != nil && got.Implements(reflect.TypeFor[graphql.Marshaler]()):
				field.Type = reflect.Zero(reflect.PointerTo(got)).Interface()
			case got.Implements(reflect.TypeFor[graphql.Marshaler]()) && scalarTypes[f.Type.Name()] != nil:
				// A typed nil must become GraphQL null before calling MarshalGQL.
				if got.Kind() == reflect.Pointer {
					field.Type = typeOf(got)
				}
			case b.ownCodec(f.Type, got):
				field.Type = typeOf(got)
			case bound >= 0 || b.abstract[f.Type.Name()] != nil || b.scalars[f.Type.Name()] != nil || scalarTypes[f.Type.Name()] != nil:
				want := b.goType(f.Type, false)
				if got == want {
					break
				}
				if field.Out = b.fieldOut(f.Type, got); field.Out != nil {
					break
				}
				if !b.pointerVariant(f.Type, got, want) {
					panic("runtime: incompatible field " + name + "." + f.Name)
				}
				field.Type = typeOf(got)
			}
			if bound >= 0 {
				overrides[bound] = field
			} else if field.Type != nil || field.Out != nil {
				overrides = append(overrides, field)
			}
		}
		var obj tableimpl.Object[*execution]
		obj.InitSparse(b.e.tables, name, nil, zero, overrides)
		if register := b.values[name]; register != nil {
			register(b.e.tables, &obj, b.batch[name] != nil)
		} else if register := b.batch[name]; register != nil {
			register(b.e.tables, &obj)
		}
	}
}
