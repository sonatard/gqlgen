package runtime

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime/internal/directives"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

// MustNewExecutableSchema links all root fields before serving requests.
func MustNewExecutableSchema(sdl string, bindings ...Binding) graphql.ExecutableSchema {
	s := gqlparser.MustLoadSchema(&ast.Source{Input: sdl})
	return linkSchema(s, bindings)
}

// MustLinkSchema links a parsed schema, including changes made by a schema
// mutator. Finish all changes before linking and treat the schema as immutable
// afterwards. ValidationSchema may supply a separate source schema.
func MustLinkSchema(s *ast.Schema, bindings ...Binding) graphql.ExecutableSchema {
	return linkSchema(s, bindings)
}

// ExecutionSchema supplies introspection on the empty Query that gqlgen
// synthesizes for mutation-only schemas. Never mutate the shared SDL.
func ExecutionSchema(s, validation *ast.Schema) *ast.Schema {
	if s.Query != nil || validation.Query == nil {
		return s
	}
	copySchema := *s
	copySchema.Types = maps.Clone(s.Types)
	q := &ast.Definition{Kind: ast.Object, Name: "Query"}
	for _, name := range []string{"__schema", "__type"} {
		if f := validation.Query.Fields.ForName(name); f != nil {
			q.Fields = append(q.Fields, f)
		}
	}
	copySchema.Query = q
	copySchema.Types[q.Name] = q
	return &copySchema
}

func linkSchema(s *ast.Schema, bindings []Binding) graphql.ExecutableSchema {
	if s.Query == nil && s.Mutation == nil && s.Subscription == nil {
		panic("runtime: expected a root operation")
	}
	e := &executable{tables: tableimpl.NewSchema[*execution](s)}
	e.tables.ComposeLists = true
	e.tables.ConvertFields = true
	e.state.SchemaData = s
	b := builder{
		bindingCount: len(bindings),

		batch: make(map[string]func(*tableimpl.Schema[*execution], *tableimpl.Object[*execution])),
		e:     e, inputs: map[string]reflect.Type{}, objects: map[string]any{},
		fields: map[string][]tableimpl.Field[*execution]{}, abstract: map[string]reflect.Type{},
		scalars: map[string]reflect.Type{}, directives: map[string]bool{},
	}
	for _, bind := range bindings {
		bind(&b)
	}
	for _, name := range directives.Generator {
		b.directives[name] = true
	}
	if b.auto != nil {
		b.auto.discover(&b)
	}
	b.validateAbstractTypes()
	aliases := make(map[string]string)
	for _, def := range b.inputDefs {
		t := b.inputs[def.Name]
		b.bindInput(def, t, inputTypeName(t, aliases))
	}
	for _, r := range b.inputResolvers {
		if b.inputs[r.name] == nil {
			panic("runtime: input resolver requires Input registration for " + r.name)
		}
	}
	for _, field := range b.pendingFields {
		field(&b, nil)
	}
	for _, link := range b.pending {
		link(&b)
	}
	if len(b.batch) > 0 {
		for _, def := range s.Types {
			if b.federated && def.Name == "Entity" {
				continue
			}
			if def.Kind != ast.Object {
				continue
			}
			for _, f := range def.Fields {
				if f.Type.Elem == nil || b.batch[f.Type.Name()] == nil {
					continue
				}
				parent := f.Type.Elem
				for parent.Elem != nil {
					parent = parent.Elem
				}
				if !parent.NonNull {
					panic("runtime: nullable batch parent in " + def.Name + "." + f.Name)
				}
			}
		}
	}
	if b.entities != nil {
		b.linkComputedRequires()
	}
	b.linkObjects()
	b.checkFieldNames()
	if s.Query != nil {
		b.linkRoot(s.Query, &e.query)
	}
	if s.Mutation != nil {
		b.linkRoot(s.Mutation, &e.mutation)
	}
	if s.Subscription != nil {
		b.linkRoot(s.Subscription, &e.subscription)
	}
	e.tables.Link()
	if b.complexity != nil {
		e.complexityEC = &execution{
			graphql.NewExecutionContextState(nil, &e.state, e.Schema(), nil),
		}
		e.complexities = e.tables.ComplexitiesOf(b.complexity)
	}
	if b.validation != nil {
		e.state.SchemaData = b.validation
	}
	if b.eventContext {
		return &eventExecutable{e}
	}
	return e
}

func (b *builder) linkRoot(def *ast.Definition, obj *tableimpl.Object[*execution]) {
	if (b.auto == nil || b.auto.root == nil) && len(def.Directives) > 0 {
		b.checkTypeDirectives(def)
		b.e.tables.RootDirectives = true
	}
	fields := b.fields[def.Name]
	const (
		typeCase = iota + 1
		schemaCase
	)
	for _, f := range def.Fields {
		if strings.HasPrefix(f.Name, "__") {
			continue
		}
		b.checkDirectives(def.Name, f)
		found := false
		if index := b.rootFields[def]; index != nil {
			found = index[f.Name] == nil
		} else {
			for i := range fields {
				if fields[i].Name == f.Name {
					found = true
					break
				}
			}
		}
		if !found {
			panic("runtime: missing resolver " + def.Name + "." + f.Name)
		}
	}
	var introspect tableimpl.Resolve[*execution]
	if def == b.e.Schema().Query {
		fields = append(
			fields,
			tableimpl.Field[*execution]{Name: "__type", Case: typeCase, IsMethod: true},
			tableimpl.Field[*execution]{Name: "__schema", Case: schemaCase, IsMethod: true},
		)
		introspect = func(ctx context.Context, ec *execution, _ any, i int, args map[string]any) (any, error) {
			switch i {
			case typeCase:
				return ec.IntrospectType(args["name"].(string))
			case schemaCase:
				return ec.IntrospectSchema()
			}
			return nil, tableimpl.NoCase(i)
		}
	}
	for i := range fields {
		fields[i].IsResolver = !fields[i].IsMethod
	}
	obj.InitSparse(b.e.tables, def.Name, introspect, nil, fields)
}

// NoArgs adapts an existing resolver without GraphQL arguments for Query,
// Mutation, Subscription or EventSubscription. A nil function remains nil
// so the linker can reject it during registration.
func NoArgs[R any](fn func(context.Context) (R, error)) func(context.Context, struct{}) (R, error) {
	if fn == nil {
		return nil
	}
	return func(ctx context.Context, _ struct{}) (R, error) { return fn(ctx) }
}

// Query binds a query field. A is a struct with one exported field per argument.
// Use struct{} for a field without arguments.
func Query[A, R any](name string, fn func(context.Context, A) (R, error)) Binding {
	return bindRoot(ast.Query, name, nil, nil, argumentResolver(fn))
}

// Mutation binds a mutation field using the same argument convention as Query.
func Mutation[A, R any](name string, fn func(context.Context, A) (R, error)) Binding {
	return bindRoot(ast.Mutation, name, nil, nil, argumentResolver(fn))
}

// Subscription binds a root field that streams values until its channel closes
// or the request is canceled.
func Subscription[A, R any](name string, fn func(context.Context, A) (<-chan R, error)) Binding {
	return bindRoot(ast.Subscription, name, tableimpl.StreamOf[R](), nil, argumentResolver(fn))
}

// EventSubscription binds a subscription field marked @subscriptionContext.
// Each event can pass its own request-derived context to response middleware.
func EventSubscription[A, R any](
	name string,
	fn func(context.Context, A) (<-chan graphql.Event[R], error),
) Binding {
	return bindRoot(
		ast.Subscription,
		name,
		tableimpl.EventStreamOf[R](),
		reflect.TypeFor[R](),
		argumentResolver(fn),
	)
}

// Index large roots once for lookup, duplicate detection and completeness.
// A nil entry means the field already has a resolver.
func (b *builder) bindRootField(def *ast.Definition, name string) *ast.FieldDefinition {
	fields := b.fields[def.Name]
	if len(def.Fields) <= 8 {
		for i := range fields {
			if fields[i].Name == name {
				panic("runtime: duplicate resolver " + name)
			}
		}
		return def.Fields.ForName(name)
	}
	index := b.rootFields[def]
	if index == nil {
		if b.rootFields == nil {
			b.rootFields = make(map[*ast.Definition]map[string]*ast.FieldDefinition)
		}
		index = make(map[string]*ast.FieldDefinition, len(def.Fields))
		for _, f := range def.Fields {
			index[f.Name] = f
		}
		// Federation may have installed resolvers before the user bindings.
		for i := range fields {
			index[fields[i].Name] = nil
		}
		b.rootFields[def] = index
		b.fields[def.Name] = slices.Grow(fields, max(0, len(def.Fields)-len(fields)))
	}
	f, ok := index[name]
	if ok {
		if f == nil {
			panic("runtime: duplicate resolver " + name)
		}
		index[name] = nil
	}
	return f
}

// Keep the binding closure out of each call site in large schemas.
//
//go:noinline
func bindRoot(
	op ast.Operation,
	name string,
	stream *tableimpl.Stream,
	eventType reflect.Type,
	resolver rootResolver,
) Binding {
	// argumentResolver guarantees func(context.Context, A) (R, error). Inspect
	// that signature once, keeping the request path statically typed.
	v := reflect.ValueOf(resolver.fn)
	t, returnType, missing := v.Type().In(1), v.Type().Out(0), v.IsNil()
	return func(b *builder) {
		b.deferField(func(b *builder, names map[string]bool) {
			def := b.e.Schema().Query
			result := returnType
			if op == ast.Subscription {
				def = b.e.Schema().Subscription
				result = result.Elem()
			}
			if op == ast.Mutation {
				def = b.e.Schema().Mutation
			}
			if def == nil || missing || strings.HasPrefix(name, "__") {
				panic("runtime: invalid root resolver " + name)
			}
			if names != nil {
				names[def.Name+"."+name] = true
				return
			}
			f := b.bindRootField(def, name)
			if f != nil && op == ast.Subscription {
				if (f.Directives.ForName("subscriptionContext") != nil) != (eventType != nil) {
					panic("runtime: subscription context mismatch for " + def.Name + "." + name)
				}
				if eventType != nil {
					result = eventType
					b.eventContext = true
				}
			}
			var typ any
			ok := f != nil
			if ok {
				typ, ok = b.result(f, result)
			}
			if !ok {
				panic("runtime: invalid result for " + def.Name + "." + name)
			}
			if t.Kind() != reflect.Struct || t.NumField() != len(f.Arguments) {
				panic("runtime: expected an argument struct for " + name)
			}
			slots := make([]string, t.NumField())
			needsTypeNames := false
			for _, arg := range f.Arguments {
				i := fieldIndex(t, arg.Name)
				b.checkInputDirectives(arg.Directives)
				if slots[i] != "" || t.Field(i).Type != b.goType(arg.Type, true) {
					panic("runtime: invalid argument " + name + "." + arg.Name)
				}
				slots[i] = arg.Name
				needsTypeNames = needsTypeNames || t.Field(i).Type == reflect.TypeFor[[]byte]()
			}
			var args []tableimpl.Arg[*execution]
			if needsTypeNames {
				// Reflection spells []byte as []uint8. Keep generated directive errors stable.
				for _, decl := range f.Arguments {
					a := b.e.tables.DefaultArg(decl)
					if b.goType(decl.Type, true) == reflect.TypeFor[[]byte]() {
						a.GoType = "[]byte"
					}
					args = append(args, a)
				}
			}
			decoder := newArgumentDecoder(t, slots)
			call := resolver.resolve(decoder)
			b.fields[def.Name] = append(
				b.fields[def.Name],
				tableimpl.Field[*execution]{
					Name:    name,
					Type:    typ,
					Resolve: call,
					Stream:  stream,
					Args:    args,
				},
			)
		})
	}
}

func (b *builder) goType(t *ast.Type, input bool) reflect.Type {
	if t.Elem != nil {
		// gqlgen binds input object lists to []*T even for non-null elements.
		if input && t.Elem.Elem == nil && b.inputs[t.Name()] != nil {
			return reflect.SliceOf(reflect.PointerTo(b.inputs[t.Name()]))
		}
		return reflect.SliceOf(b.goType(t.Elem, input))
	}
	if !input && b.abstract[t.Name()] != nil {
		return b.abstract[t.Name()]
	}
	typ := b.scalars[t.Name()]
	if typ == nil {
		typ = scalarTypes[t.Name()]
	}
	if input && typ == nil {
		typ = b.inputs[t.Name()]
	}
	if typ == nil {
		if !input && b.objects[t.Name()] != nil {
			if b.values[t.Name()] != nil && t.NonNull {
				return reflect.TypeOf(b.objects[t.Name()]).Elem().Elem()
			}
			return reflect.TypeOf(b.objects[t.Name()]).Elem()
		}
		panic("runtime: unregistered type " + t.Name())
	}
	if !t.NonNull && typ.Kind() != reflect.Map && typ.Kind() != reflect.Slice {
		return reflect.PointerTo(typ)
	}
	return typ
}

// Only the call into the application depends on its argument and result types.
// Link the decoder separately so a binding can be reused across schemas.
type rootResolver struct {
	fn   any
	call func(context.Context, *argumentDecoder, map[string]any) (any, error)
}

func (r rootResolver) resolve(decoder *argumentDecoder) tableimpl.Resolve[*execution] {
	return func(ctx context.Context, _ *execution, _ any, _ int, args map[string]any) (any, error) {
		return r.call(ctx, decoder, args)
	}
}

// Copy and clear A directly in the root adapter. Calling decodeArguments
// here emits a separate generic dictionary for each root argument type.
func argumentResolver[A, R any](fn func(context.Context, A) (R, error)) rootResolver {
	return rootResolver{
		fn: fn,
		call: func(ctx context.Context, decoder *argumentDecoder, args map[string]any) (any, error) {
			var a A
			if decoder != nil {
				frame := decoder.read(args)
				ptr := frame.ptr.(*A)
				a = *ptr
				*ptr = *new(A)
				decoder.put(frame)
			}
			return fn(ctx, a)
		},
	}
}

type argumentDecoder struct {
	slots []string
	pool  sync.Pool
}

// Each setter refers only to fields of its own pooled argument struct.
type argumentFrame struct {
	ptr any
	set []func(any)
}

func newArgumentDecoder(t reflect.Type, slots []string) *argumentDecoder {
	if len(slots) == 0 {
		return nil
	}
	return &argumentDecoder{slots: slots, pool: sync.Pool{New: func() any {
		return newArgumentFrame(t, nil)
	}}}
}

// Directive arguments arrive in SDL order, while resolvers read a named
// map in Go struct order. Both use the same bound field setters.
func newArgumentFrame(t reflect.Type, order []int) *argumentFrame {
	ptr := reflect.New(t)
	frame := &argumentFrame{ptr: ptr.Interface(), set: make([]func(any), t.NumField())}
	for i := range frame.set {
		slot := i
		if order != nil {
			slot = order[i]
		}
		frame.set[i] = argumentSetter(ptr.Elem().Field(slot))
	}
	return frame
}

func argumentSetter(v reflect.Value) func(any) {
	switch dst := v.Addr().Interface().(type) {
	case *string:
		return func(x any) { *dst = x.(string) }
	case *int:
		return func(x any) { *dst = x.(int) }
	case *bool:
		return func(x any) { *dst = x.(bool) }
	case *float64:
		return func(x any) { *dst = x.(float64) }
	case **string:
		return func(x any) { *dst = x.(*string) }
	case **int:
		return func(x any) { *dst = x.(*int) }
	case **bool:
		return func(x any) { *dst = x.(*bool) }
	case **float64:
		return func(x any) { *dst = x.(*float64) }
	default:
		return func(x any) { v.Set(reflect.ValueOf(x)) }
	}
}

// Keep the map walk and pool lookup out of each generic instantiation.
func (d *argumentDecoder) read(args map[string]any) *argumentFrame {
	frame := d.pool.Get().(*argumentFrame)
	for i, key := range d.slots {
		if x := args[key]; x != nil {
			frame.set[i](x)
		}
	}
	return frame
}

func decodeArguments[A any](d *argumentDecoder, args map[string]any) A {
	var zero A
	if d == nil {
		return zero
	}
	frame := d.read(args)
	ptr := frame.ptr.(*A)
	a := *ptr
	*ptr = zero
	d.put(frame)
	return a
}

// Keep the pool return out of each instantiated resolver.
//
//go:noinline
func (d *argumentDecoder) put(frame *argumentFrame) { d.pool.Put(frame) }
