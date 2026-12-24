package runtime

import (
	"context"
	"fmt"
	"reflect"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime/internal/subgraph"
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
	return computedField(
		parent,
		name,
		func(_ context.Context, p *P) (R, error) { return fn(p) },
		true,
	)
}

func computedField[P, R any](
	parent, name string,
	fn func(context.Context, *P) (R, error),
	method bool,
) Binding {
	return func(b *builder) {
		b.pending = append(b.pending, func(b *builder) {
			def := b.e.Schema().Types[parent]
			if _, ok := b.objects[parent].(**P); !ok || def == nil || fn == nil {
				panic("runtime: invalid parent " + parent)
			}
			f := def.Fields.ForName(name)
			if f == nil || len(f.Arguments) != 0 {
				panic("runtime: invalid computed field " + parent + "." + name)
			}
			typ, ok := b.result(f, reflect.TypeFor[R]())
			if !ok {
				panic("runtime: invalid computed field " + parent + "." + name)
			}
			for _, prev := range b.fields[parent] {
				if prev.Name == name {
					panic("runtime: duplicate field " + parent + "." + name)
				}
			}
			b.fields[parent] = append(b.fields[parent], tableimpl.Field[*execution]{
				Name:     name,
				Type:     typ,
				IsMethod: method,
				Resolve: func(ctx context.Context, _ *execution, obj any, _ int, _ map[string]any) (any, error) {
					return fn(ctx, obj.(*P))
				},
			})
		})
	}
}

// Group paths at link time so sibling requirements share one private copy
// of each nested model, even when declared on different computed fields.
type externalField struct {
	name     string
	part     keyPart
	children externalFields
}

type externalFields []externalField

func (fields *externalFields) add(
	b *builder,
	def *ast.Definition,
	parent string,
	t reflect.Type,
	p keyPart,
) {
	name := p.path[0]
	f := def.Fields.ForName(name)
	p.slot, _ = b.modelField(def.Name, f, t)
	ft := t.Field(p.slot).Type
	var field *externalField
	for i := range *fields {
		if (*fields)[i].name == name {
			field = &(*fields)[i]
			break
		}
	}
	if field == nil {
		*fields = append(*fields, externalField{name: name, part: p})
		field = &(*fields)[len(*fields)-1]
	}
	if len(p.path) == 1 {
		if ft != scalarTypes[p.typ] {
			panic("runtime: incompatible external field " + parent + "." + name)
		}
		return
	}
	if ft.Kind() == reflect.Pointer {
		ft = ft.Elem()
	}
	if ft.Kind() != reflect.Struct {
		panic("runtime: incompatible external field " + parent + "." + name)
	}
	p.path = p.path[1:]
	field.children.add(b, b.e.Schema().Types[f.Type.Name()], parent+"."+name, ft, p)
}

func (fields externalFields) populate(
	ctx context.Context,
	dst reflect.Value,
	rep map[string]any,
) error {
	for i := range fields {
		f := &fields[i]
		raw := rep[f.name]
		if len(f.children) == 0 {
			if err := f.part.set(ctx, dst, raw); err != nil {
				return err
			}
			continue
		}
		sub, ok := raw.(map[string]any)
		if !ok || sub == nil {
			return fmt.Errorf("expected an object for external field %s", f.name)
		}
		child := dst.Field(f.part.slot)
		if child.Kind() == reflect.Pointer {
			clone := reflect.New(child.Type().Elem())
			if !child.IsNil() {
				clone.Elem().Set(child.Elem())
			}
			child.Set(clone)
			child = clone.Elem()
		}
		if err := f.children.populate(ctx, child, sub); err != nil {
			return fmt.Errorf("external field %s: %w", f.name, err)
		}
	}
	return nil
}

func registerEntity[T any](b *builder, def *ast.Definition, resolve entityResolver) {
	Object[T](def.Name)(b)
	var required externalFields
	parts, err := subgraph.Requirements(b.e.Schema(), def)
	if err != nil {
		panic("runtime: " + err.Error())
	}
	if len(parts) == 0 {
		b.entities[def.Name] = resolve
		return
	}
	// Field names and struct tags may be registered after the entity.
	b.pending = append(b.pending, func(b *builder) {
		for _, field := range parts {
			required.add(
				b,
				def,
				def.Name,
				reflect.TypeFor[T](),
				keyPart{path: field.Path, typ: field.Type},
			)
		}
	})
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
		if err := required.populate(ctx, v, rep); err != nil {
			return nil, graphql.ErrorOnPath(ctx, err)
		}
		return &dst, nil
	}
}
