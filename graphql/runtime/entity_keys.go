package runtime

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime/internal/subgraph"
	"github.com/99designs/gqlgen/plugin/federation/fedruntime"
)

type keyPart struct {
	path             []string
	missing, invalid []string
	typ              string
	slot             int
}

// EntityLookup binds one @key selection to a typed resolver.
type EntityLookup[T any] struct {
	fields string
	bind   func([]keyPart) entityResolver
}

// Key binds fields in a key selection to an argument struct. Nested names
// concatenate their path, so hello { name } maps to HelloName.
func Key[A, T any](fields string, fn func(context.Context, A) (*T, error)) EntityLookup[T] {
	return EntityLookup[T]{fields: fields, bind: func(parts []keyPart) entityResolver {
		t := reflect.TypeFor[A]()
		if fn == nil || t.Kind() != reflect.Struct || t.NumField() != len(parts) {
			panic("runtime: invalid key arguments for " + fields)
		}
		used := make([]bool, len(parts))
		for i, p := range parts {
			slot := fieldIndex(t, strings.Join(p.path, ""))
			if used[slot] || t.Field(slot).Type != scalarTypes[p.typ] {
				panic("runtime: incompatible key field " + strings.Join(p.path, "."))
			}
			used[slot] = true
			parts[i].slot = slot
		}
		return func(ctx context.Context, rep map[string]any) (any, error) {
			var a A
			dst := reflect.ValueOf(&a).Elem()
			for _, p := range parts {
				raw, _ := p.read(rep)
				err := p.set(ctx, dst, raw)
				if err != nil {
					return nil, fmt.Errorf("decoding key %s: %w", strings.Join(p.path, "."), err)
				}
			}
			return fn(ctx, a)
		}
	}}
}

// EntityKeys registers one lookup for each key on an entity. The first
// complete key in SDL order wins, independent of Go registration order.
func EntityKeys[T any](name string, lookups ...EntityLookup[T]) Binding {
	return func(b *builder) {
		s := b.e.Schema()
		def := s.Types[name]
		if b.entities == nil {
			panic("runtime: expected one lookup per key on " + name)
		}
		selections := make([]string, len(lookups))
		for i, l := range lookups {
			selections[i] = l.fields
		}
		matches, err := subgraph.MatchKeys(s, name, selections)
		if err != nil {
			panic("runtime: " + err.Error())
		}
		type plan struct {
			parts   []keyPart
			resolve entityResolver
		}
		plans := make([]plan, len(matches))
		for i, m := range matches {
			parts := keyParts(m.Fields)
			plans[i] = plan{parts, lookups[m.Index].bind(parts)}
		}
		registerEntity[T](b, def, func(ctx context.Context, rep map[string]any) (any, error) {
			for _, plan := range plans {
				if keyFailure(plan.parts, rep) != "" {
					continue
				}
				result, err := plan.resolve(ctx, rep)
				if err != nil {
					return nil, fmt.Errorf("resolving Entity %q: %w", name, err)
				}
				return result, nil
			}
			reasons := make([]string, len(plans))
			for i, plan := range plans {
				reasons[i] = "type not found due to " + keyFailure(plan.parts, rep) + " for " + name
			}
			err := fmt.Errorf(
				"%w for %s due to %s",
				fedruntime.ErrTypeNotFound,
				name,
				strings.Join(reasons, "\n"),
			)
			return nil, fmt.Errorf("finding resolver for Entity %q: %w", name, err)
		})
	}
}

func keyParts(fields []subgraph.KeyField) []keyPart {
	parts := make([]keyPart, len(fields))
	for i, f := range fields {
		part := keyPart{path: f.Path, typ: f.Type}
		for _, k := range f.Path {
			part.missing = append(part.missing, fmt.Sprintf("missing Key Field %q", k))
			part.invalid = append(
				part.invalid,
				fmt.Sprintf("nested Key Field %q value not matching map[string]any", k),
			)
		}
		parts[i] = part
	}
	return parts
}

func (p keyPart) read(rep map[string]any) (any, string) {
	for i, key := range p.path {
		value, ok := rep[key]
		if !ok {
			return nil, p.missing[i]
		}
		if i == len(p.path)-1 {
			return value, ""
		}
		rep, ok = value.(map[string]any)
		if !ok {
			return nil, p.invalid[i]
		}
	}
	panic("runtime: empty key path")
}

func keyFailure(parts []keyPart, rep map[string]any) string {
	allNull := true
	for _, p := range parts {
		v, reason := p.read(rep)
		if reason != "" {
			return reason
		}
		if v != nil {
			allNull = false
		}
	}
	if allNull {
		return "all null value KeyFields"
	}
	return ""
}

func (p keyPart) set(ctx context.Context, dst reflect.Value, raw any) error {
	field := dst.Field(p.slot)
	var err error
	switch p.typ {
	case "ID":
		var value string
		value, err = graphql.UnmarshalID(raw)
		field.SetString(value)
	case "String":
		var value string
		value, err = graphql.UnmarshalString(raw)
		field.SetString(value)
	case "Int":
		var value int
		value, err = graphql.UnmarshalInt(raw)
		field.SetInt(int64(value))
	case "Float":
		var value float64
		value, err = graphql.UnmarshalFloatContext(ctx, raw)
		field.SetFloat(value)
	case "Boolean":
		var value bool
		value, err = graphql.UnmarshalBoolean(raw)
		field.SetBool(value)
	}
	return err
}
