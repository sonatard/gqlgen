package runtime

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime/internal/directives"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

func valueOrZero(x any, t reflect.Type) reflect.Value {
	if x == nil {
		return reflect.Zero(t)
	}
	return reflect.ValueOf(x)
}

func invoke(fn reflect.Value, args []reflect.Value) (any, error) {
	out := fn.Call(args)
	if len(out) == 2 && !out[1].IsNil() {
		return out[0].Interface(), out[1].Interface().(error)
	}
	return out[0].Interface(), nil
}

func (d *discovery) add(
	def *ast.Definition,
	f *ast.FieldDefinition,
	fn reflect.Value,
	root, method bool,
) {
	key := def.Name + "." + f.Name
	t := fn.Type()
	if order := d.auto.orders[key]; method && order != nil {
		copyField := *f
		copyField.Arguments = nil
		for _, name := range order {
			copyField.Arguments = append(copyField.Arguments, f.Arguments.ForName(name))
		}
		f = &copyField
	}
	offset := 0
	if method {
		offset++
	}
	ctxArg := t.NumIn() > offset && t.In(offset) == reflect.TypeFor[context.Context]()
	if ctxArg {
		offset++
	}
	if !root && !method {
		offset++
	}
	if (!method && !ctxArg) || t.NumIn() != offset+len(f.Arguments) || t.NumOut() < 1 ||
		t.NumOut() > 2 ||
		(!method && t.NumOut() != 2) ||
		(t.NumOut() == 2 && t.Out(1) != reflect.TypeFor[error]()) {
		panic("invalid signature; register a typed resolver")
	}
	g, _ := directives.ParseGoField(f.Directives.ForName("goField"))
	result := t.Out(0)
	if def == d.e.Schema().Subscription && d.auto.streams[f.Name] != nil {
		result = result.Elem()
		if event := d.auto.events[f.Name]; event != nil {
			result = event
		}
	}
	if !root && !method {
		p := t.In(1)
		// A generated batch resolver receives a slice even when enabled only in YAML.
		if p.Kind() == reflect.Slice {
			g.Batch = true
		}
		if g.Batch {
			if p.Kind() != reflect.Slice || result.Kind() != reflect.Slice {
				panic("expected batch slices")
			}
			p = p.Elem()
			result = result.Elem()
		}
		if p.Kind() != reflect.Pointer {
			panic("expected parent pointer")
		}
		d.infer(ast.NamedType(def.Name, nil), p)
	}
	for i, a := range f.Arguments {
		argType := t.In(offset + i)
		if d.federated && g.Batch && a.Name == "_federationRequires" {
			argType = argType.Elem()
		}
		d.infer(a.Type, argType)
	}
	d.infer(f.Type, result)
	d.calls = append(d.calls, func() {
		if d.bound(def.Name, f.Name) {
			return
		}
		d.check(key, func() {
			typ, ok := d.result(f, result)
			var out *tableimpl.Out[*execution]
			if !ok && (method || d.variant(f.Type.NamedType, result) != nil) {
				out = d.fieldOut(f.Type, result)
			}
			if !ok && out == nil {
				if d.e.Schema().Types[f.Type.Name()].Kind == ast.Scalar &&
					withoutPointer(result).Kind() != reflect.Struct {
					panic(
						"incompatible resolver result " + result.String() + " for " + f.Type.Name() + "; use one Go type per scalar or adapt the resolver",
					)
				}
				panic("incompatible resolver result " + result.String())
			}
			field := tableimpl.Field[*execution]{
				Name:       f.Name,
				Type:       typ,
				Out:        out,
				IsResolver: !root && !method,
				IsMethod:   method,
				Concurrent: method && ctxArg,
			}
			for i, a := range f.Arguments {
				d.checkInputDirectives(a.Directives)
				arg := d.e.tables.DefaultArg(a)
				got := t.In(offset + i)
				want := d.goType(a.Type, true)
				switch {
				case got == want, d.federated && g.Batch && a.Name == "_federationRequires":
					// Use the schema's default codec.
				case method && a.DefaultValue != nil && got == withoutPointer(want),
					reflect.PointerTo(withoutPointer(got)).Implements(reflect.TypeFor[graphql.ContextUnmarshaler]()):
					arg = tableimpl.Arg[*execution]{Name: a.Name, Type: typeOf(got)}
				default:
					in := d.fieldIn(a.Type, got)
					if in == nil {
						panic(
							"invalid argument " + a.Name + ": got " + got.String() + ", expected " + want.String() + "; use one Go type per scalar or adapt the resolver",
						)
					}
					arg = tableimpl.Arg[*execution]{Name: a.Name, In: in}
				}
				if got == reflect.TypeFor[[]byte]() {
					arg.GoType = "[]byte"
				}
				field.Args = append(field.Args, arg)
			}
			if root {
				if def == d.e.Schema().Subscription {
					field.Stream = d.auto.streams[f.Name]
				}
				d.bindRootField(def, f.Name)
			}
			call := func(ctx context.Context, obj any, args map[string]any) (any, error) {
				in := make([]reflect.Value, 0, 8)
				if method {
					in = append(in, reflect.ValueOf(obj))
				}
				if ctxArg {
					in = append(in, reflect.ValueOf(ctx))
				}
				if !root && !method {
					in = append(in, reflect.ValueOf(obj))
				}
				for i, a := range f.Arguments {
					in = append(in, valueOrZero(args[a.Name], t.In(offset+i)))
				}
				return invoke(fn, in)
			}
			field.Resolve = func(ctx context.Context, _ *execution, obj any, _ int, args map[string]any) (any, error) {
				return call(ctx, obj, args)
			}
			switch fast := fn.Interface().(type) {
			case func(context.Context) (string, error):
				field.Resolve = func(ctx context.Context, _ *execution, _ any, _ int, _ map[string]any) (any, error) { return fast(ctx) }
			case func(context.Context) (bool, error):
				field.Resolve = func(ctx context.Context, _ *execution, _ any, _ int, _ map[string]any) (any, error) { return fast(ctx) }
			}
			if has := d.auto.getters[key].has; method && !f.Type.NonNull && has != "" {
				check, ok := t.In(0).MethodByName(has)
				if !ok {
					panic("missing presence method " + has)
				}
				resolve := field.Resolve
				field.Resolve = func(ctx context.Context, ec *execution, obj any, i int, args map[string]any) (any, error) {
					if !check.Func.Call([]reflect.Value{reflect.ValueOf(obj)})[0].Bool() {
						return nil, nil
					}
					return resolve(ctx, ec, obj, i, args)
				}
			}
			if g.Batch {
				batch := func(ctx context.Context, parents any, args map[string]any, _ map[int]int) (any, error) {
					return call(ctx, parents, args)
				}
				if d.federated && f.Arguments.ForName("_federationRequires") != nil {
					batch = federationBatch(call)
				}
				d.batchField(&field, def.Name, t.In(1), batch)
			}
			d.fields[def.Name] = append(d.fields[def.Name], field)
		})
	})
}

func (d *discovery) directivesFrom(v reflect.Value) {
	if v.Kind() != reflect.Struct {
		panic("runtime: expected directive struct")
	}
	for _, name := range slices.Sorted(maps.Keys(d.e.Schema().Directives)) {
		def := d.e.Schema().Directives[name]
		if d.directives[name] {
			continue
		}
		found := false
		for i := range v.NumField() {
			fn := v.Field(i)
			if !v.Type().Field(i).IsExported() ||
				!strings.EqualFold(v.Type().Field(i).Name, name) ||
				fn.Kind() != reflect.Func {
				continue
			}
			found = true
			d.check("@"+name, func() {
				t := fn.Type()
				if t.NumIn() != 3+len(def.Arguments) || t.NumOut() != 2 ||
					t.In(0) != reflect.TypeFor[context.Context]() ||
					t.In(1) != reflect.TypeFor[any]() ||
					t.In(2) != reflect.TypeFor[graphql.Resolver]() ||
					t.Out(0) != reflect.TypeFor[any]() ||
					t.Out(1) != reflect.TypeFor[error]() {
					panic("invalid directive signature")
				}
				for j, a := range def.Arguments {
					d.infer(a.Type, t.In(j+3))
				}
				d.directives[name] = true
				for _, loc := range def.Locations {
					if loc == ast.LocationField {
						d.e.tables.FieldDirectives = true
					}
				}
				d.calls = append(d.calls, func() {
					d.check("@"+name, func() {
						var args []tableimpl.Arg[*execution]
						for j, a := range def.Arguments {
							if got := t.In(j + 3); d.variant(a.Type.NamedType, got) != nil {
								args = append(
									args,
									tableimpl.Arg[*execution]{
										Name: a.Name,
										In:   d.fieldIn(a.Type, got),
									},
								)
								continue
							}
							if t.In(j+3) != d.goType(a.Type, true) {
								panic("invalid argument " + a.Name)
							}
							args = append(args, d.e.tables.DefaultArg(a))
						}
						var dir tableimpl.DirectiveDef[*execution]
						fast, ok := reflect.TypeAssert[func(context.Context, any, graphql.Resolver) (any, error)](
							fn,
						)
						dir.Init(
							d.e.tables,
							name,
							args,
							func(ctx context.Context, _ *execution, obj any, next graphql.Resolver, values []any) (any, error) {
								if ok {
									return fast(ctx, obj, next)
								}
								// Keep common directive arguments on the caller's stack.
								// append grows the slice for larger signatures.
								in := make([]reflect.Value, 0, 12)
								in = append(in,
									reflect.ValueOf(ctx),
									valueOrZero(obj, t.In(1)),
									reflect.ValueOf(next))
								for j, x := range values {
									in = append(in, valueOrZero(x, t.In(j+3)))
								}
								return invoke(fn, in)
							},
							func(*execution) bool { return !fn.IsNil() },
						)
					})
				})
			})
		}
		if !found && name != "defer" && !directives.Linked(name) && def.Position != nil &&
			def.Position.Src != nil &&
			!def.Position.Src.BuiltIn {
			MissingDirective(name)(d.builder)
			if slices.Contains(def.Locations, ast.LocationField) {
				d.e.tables.FieldDirectives = true
			}
		}
	}
}
