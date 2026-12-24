package runtime

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime/internal/directives"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

type autoBindings struct {
	getters    map[string]getter
	events     map[string]reflect.Type
	variants   map[string]map[reflect.Type]*scalarCodecs
	streams    map[string]*tableimpl.Stream
	orders     map[string][]string
	root, dirs any
	discover   func(*builder)
}

// Stream supplies the typed channel receiver for a discovered subscription.
func Stream[T any](field string) Binding {
	return func(b *builder) {
		a := b.autoBindings()
		if a.streams == nil {
			a.streams = map[string]*tableimpl.Stream{}
		}
		a.streams[field] = tableimpl.StreamOf[T]()
	}
}

// EventStream binds a discovered subscription returning graphql.Event[T].
func EventStream[T any](field string) Binding {
	return func(b *builder) {
		a := b.autoBindings()
		if a.events == nil {
			a.events = map[string]reflect.Type{}
		}
		if a.streams == nil {
			a.streams = map[string]*tableimpl.Stream{}
		}
		a.events[field] = reflect.TypeFor[T]()
		a.streams[field] = tableimpl.EventStreamOf[T]()
		b.eventContext = true
	}
}

type getter struct{ method, has string }

// Getter selects the generated getter and optional presence method.
func Getter(parent, field, method, has string) Binding {
	return func(b *builder) {
		a := b.autoBindings()
		if a.getters == nil {
			a.getters = map[string]getter{}
		}
		a.getters[parent+"."+field] = getter{method, has}
	}
}

// MethodOrder gives the Go parameter order when it differs from SDL order.
func MethodOrder(parent, field string, args ...string) Binding {
	return func(b *builder) {
		a := b.autoBindings()
		if a.orders == nil {
			a.orders = map[string][]string{}
		}
		a.orders[parent+"."+field] = args
	}
}

func (b *builder) autoBindings() *autoBindings {
	if b.auto == nil {
		b.auto = &autoBindings{discover: discover}
	}
	return b.auto
}

// Resolvers discovers bindings from a generated ResolverRoot implementation.
// Factories run once at link time. Their results must be safe to share.
func Resolvers(root any) Binding {
	return func(b *builder) {
		auto := b.autoBindings()
		if root == nil || auto.root != nil {
			panic("runtime: expected one resolver root")
		}
		auto.root = root
	}
}

// Directives binds exported function fields of a generated DirectiveRoot.
func Directives(root any) Binding {
	return func(b *builder) {
		auto := b.autoBindings()
		if root == nil || auto.dirs != nil {
			panic("runtime: expected one directive root")
		}
		auto.dirs = root
	}
}

type discovery struct {
	*builder
	explicit map[string]bool
	problems []string
	inferred map[string]reflect.Type
	seen     map[string]reflect.Type
	calls    []func()
}

func (d *discovery) check(key string, fn func()) {
	defer func() {
		if x := recover(); x != nil {
			d.problems = append(d.problems, fmt.Sprintf("%s: %v", key, x))
		}
	}()
	fn()
}

func discover(b *builder) {
	d := &discovery{
		builder:  b,
		inferred: map[string]reflect.Type{},
		seen:     map[string]reflect.Type{},
	}
	s := b.e.Schema()
	if b.auto.dirs != nil {
		d.directivesFrom(reflect.Indirect(reflect.ValueOf(b.auto.dirs)))
	}
	if b.auto.root != nil {
		d.explicit = make(map[string]bool)
		for _, field := range b.pendingFields {
			field(b, d.explicit)
		}
		d.resolverMethods(reflect.ValueOf(b.auto.root))
		for _, name := range slices.Sorted(maps.Keys(b.objects)) {
			z := b.objects[name]
			d.model(s.Types[name], reflect.TypeOf(z).Elem().Elem())
		}
		for _, name := range slices.Sorted(maps.Keys(b.inputs)) {
			t := b.inputs[name]
			d.model(s.Types[name], t)
		}
		for name := range b.abstract {
			for _, o := range s.GetPossibleTypes(s.Types[name]) {
				if o.Kind == ast.Object && b.objects[o.Name] == nil {
					d.problems = append(d.problems, "register Object[T](\""+o.Name+"\") for "+name)
				}
			}
		}
	}
	if len(d.problems) > 0 {
		slices.Sort(d.problems)
		panic("runtime: " + strings.Join(slices.Compact(d.problems), "\n"))
	}
	b.pending = append(b.pending, func(b *builder) {
		for _, call := range d.calls {
			call()
		}
		if b.auto.root != nil {
			for _, def := range []*ast.Definition{s.Query, s.Mutation, s.Subscription} {
				if def == nil {
					continue
				}
				for _, f := range def.Fields {
					if !strings.HasPrefix(f.Name, "__") && !d.bound(def.Name, f.Name) {
						d.problems = append(
							d.problems,
							"register "+def.Name+" resolver for "+f.Name,
						)
					}
				}
			}
		}
		if len(d.problems) > 0 {
			slices.Sort(d.problems)
			panic("runtime: " + strings.Join(slices.Compact(d.problems), "\n"))
		}
	})
}

// Reserve every resolver before following model fields. A return type can
// lead to a model whose factory appears later in the method set.
func (d *discovery) resolverMethods(v reflect.Value) {
	var register []func()
	s := d.e.Schema()
	for i := range v.NumMethod() {
		m := v.Type().Method(i)
		def := s.Types[m.Name]
		if m.Name == "Entity" && d.federated {
			continue
		}
		if def == nil || def.Kind != ast.Object || m.Type.NumIn() != 1 || m.Type.NumOut() != 1 {
			continue
		}
		d.check(m.Name, func() {
			r := v.Method(i).Call(nil)[0]
			methods := map[string]int{}
			for j := range r.NumMethod() {
				name := methodKey(r.Type().Method(j).Name)
				if _, exists := methods[name]; exists {
					methods[name] = -1
					continue
				}
				methods[name] = j
			}
			root := def == s.Query || def == s.Mutation || def == s.Subscription
			for _, f := range def.Fields {
				if strings.HasPrefix(f.Name, "__") {
					continue
				}
				key := def.Name + "." + f.Name
				if d.explicit[key] || d.bound(def.Name, f.Name) {
					continue
				}
				if j, ok := methods[methodKey(f.Name)]; ok {
					if j < 0 {
						panic("ambiguous resolver " + methodKey(f.Name))
					}
					d.explicit[key] = true
					register = append(
						register,
						func() { d.check(key, func() { d.add(def, f, r.Method(j), root, false) }) },
					)
				}
			}
		})
	}
	for _, fn := range register {
		fn()
	}
}

func methodKey(name string) string { return strings.ToLower(strings.ReplaceAll(name, "_", "")) }

func findMethod(t reflect.Type, name string) *reflect.Method {
	var found *reflect.Method
	for m := range t.Methods() {
		if methodKey(m.Name) == methodKey(name) {
			if found != nil {
				panic("ambiguous method; register Resolver")
			}
			found = &m
		}
	}
	return found
}

func (d *discovery) bound(parent, name string) bool {
	for _, override := range d.fields[parent] {
		if override.Name == name {
			return true
		}
	}
	return false
}

func (d *discovery) infer(a *ast.Type, t reflect.Type) {
	if strings.HasPrefix(t.Name(), "Omittable[") &&
		t.PkgPath() == reflect.TypeFor[graphql.Omittable[int]]().PkgPath() {
		t = t.Field(0).Type
	}
	for a.Elem != nil && t.Kind() == reflect.Slice {
		a = a.Elem
		t = t.Elem()
	}
	t = withoutPointer(t)
	n := a.Name()
	def := d.e.Schema().Types[n]
	if old := d.inferred[n]; old != nil && old != t {
		panic(
			fmt.Sprintf("ambiguous %s: %s and %s; register Object or Input explicitly", n, old, t),
		)
	}
	switch def.Kind {
	case ast.Object, ast.InputObject:
		if d.e.tables.HasObject(n) || def == d.e.Schema().Query ||
			d.objects[n] != nil || d.inputs[n] != nil {
			return
		}
		if t.Kind() != reflect.Struct {
			panic("register Object or Input for " + n)
		}
		d.inferred[n] = t
		if def.Kind == ast.Object {
			d.objects[n] = typeOf(reflect.PointerTo(t))
		} else {
			inputBinding(n, typeOf(t))(d.builder)
		}
		d.model(def, t)
	case ast.Interface, ast.Union:
		if d.abstract[n] == nil {
			if t.Kind() != reflect.Interface {
				panic("register Interface or Union for " + n)
			}
			d.abstract[n] = t
			d.e.tables.RegisterType(n, typeOf(t))
		}
	case ast.Scalar, ast.Enum:
		if scalarTypes[n] != nil || d.scalars[n] != nil {
			return
		}
		if !t.Implements(reflect.TypeFor[graphql.Marshaler]()) ||
			!reflect.PointerTo(t).Implements(reflect.TypeFor[graphql.Unmarshaler]()) {
			panic("register ScalarFunc or Enum for " + n)
		}
		d.scalars[n] = t
		d.e.tables.RegisterType(n, typeOf(t))
	}
}

func (d *discovery) model(def *ast.Definition, t reflect.Type) {
	if d.seen[def.Name] != nil || t.Kind() != reflect.Struct {
		return
	}
	d.seen[def.Name] = t
	for _, f := range def.Fields {
		key := def.Name + "." + f.Name
		d.check(key, func() {
			if d.bound(def.Name, f.Name) || d.explicit[key] || d.inputResolvers[f].name != "" {
				return
			}
			g, _ := directives.ParseGoField(f.Directives.ForName("goField"))
			if def.Kind == ast.Object {
				schema := d.e.Schema()
				if target := schema.Types[f.Type.NamedType]; target != nil &&
					(target == schema.Query || target == schema.Mutation || target == schema.Subscription) {
					queryReference[*struct{}](def.Name, f.Name, g.Batch)(d.builder)
					return
				}
				if g.ForceResolver || g.Batch {
					d.calls = append(d.calls, func() {
						if !d.bound(def.Name, f.Name) {
							d.problems = append(d.problems, "register Resolver or Batch for "+key)
						}
					})
					return
				}
				name := f.Name
				if g.Name != "" {
					name = g.Name
				}
				if g, ok := d.auto.getters[key]; ok {
					name = g.method
				}
				m := findMethod(reflect.PointerTo(t), name)
				if m != nil && d.fieldNames[key] == nil {
					for field := range t.Fields() {
						if field.IsExported() && strings.EqualFold(field.Name, name) {
							panic("ambiguous method and field; register FieldName or Resolver")
						}
					}
					d.add(def, f, m.Func, false, true)
					return
				}
			}
			if def.Kind == ast.Object {
				d.infer(f.Type, d.objectField(def.Name, f, t))
			} else {
				slot, _ := d.modelField(def.Name, f, t)
				d.infer(f.Type, t.Field(slot).Type)
			}
			if len(f.Arguments) > 0 {
				StoredField(def.Name, f.Name)(d.builder)
			}
		})
	}
}
