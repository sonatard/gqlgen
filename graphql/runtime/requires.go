package runtime

import (
	"context"
	"reflect"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

// Computed binds an argument-free object field to a typed function.
func Computed[P, R any](parent, name string, fn func(context.Context, *P) (R, error)) Binding {
	return computedField(parent, name, fn, false)
}

// ComputedMethod binds an argument-free model method returning a value and an error.
func ComputedMethod[P, R any](parent, name string, fn func(*P) (R, error)) Binding {
	if fn == nil {
		panic("runtime: invalid method " + parent + "." + name)
	}
	return computedField(parent, name, func(_ context.Context, p *P) (R, error) { return fn(p) }, true)
}

func computedField[P, R any](parent, name string, fn func(context.Context, *P) (R, error), method bool) Binding {
	return func(b *builder) {
		b.pending = append(b.pending, func(b *builder) {
			def := b.e.Schema().Types[parent]
			if _, ok := b.objects[parent].(**P); !ok || def == nil || fn == nil {
				panic("runtime: invalid parent " + parent)
			}
			f := def.Fields.ForName(name)
			if f == nil || len(f.Arguments) != 0 || b.goType(f.Type, false) != reflect.TypeFor[R]() {
				panic("runtime: invalid computed field " + parent + "." + name)
			}
			for _, prev := range b.fields[parent] {
				if prev.Name == name {
					panic("runtime: duplicate field " + parent + "." + name)
				}
			}
			b.fields[parent] = append(b.fields[parent], tableimpl.Field[*execution]{
				Name: name, IsMethod: method, Resolve: func(ctx context.Context, _ *execution, obj any, _ int, _ map[string]any) (any, error) {
					return fn(ctx, obj.(*P))
				},
			})
		})
	}
}

func registerEntity[T any](b *builder, def *ast.Definition, resolve entityResolver) {
	Object[T](def.Name)(b)
	var required []keyPart
	seen := map[string]bool{}
	for _, f := range def.Fields {
		d := f.Directives.ForName("requires")
		if d == nil {
			continue
		}
		parts, _ := parseKey(b.e.Schema(), def, d.Arguments.ForName("fields").Value.Raw)
		for _, p := range parts {
			name := p.path[0]
			if len(p.path) != 1 || def.Fields.ForName(name).Directives.ForName("external") == nil {
				panic("runtime: expected a direct external field for " + def.Name + "." + f.Name)
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			t := reflect.TypeFor[T]()
			p.slot = fieldIndex(t, name)
			if t.Field(p.slot).Type != scalarTypes[p.typ] {
				panic("runtime: incompatible external field " + def.Name + "." + name)
			}
			required = append(required, p)
		}
	}
	if len(required) == 0 {
		b.entities[def.Name] = resolve
		return
	}
	b.entities[def.Name] = func(ctx context.Context, rep map[string]any) (any, error) {
		value, err := resolve(ctx, rep)
		if err != nil {
			return nil, err
		}
		src := value.(*T)
		if src == nil {
			return nil, nil
		}
		// A resolver may return a shared cached model for several representations.
		dst := *src
		v := reflect.ValueOf(&dst).Elem()
		for _, p := range required {
			if err := p.set(ctx, v, rep[p.path[0]]); err != nil {
				return nil, graphql.ErrorOnPath(ctx, err)
			}
		}
		return &dst, nil
	}
}
