package runtime

import (
	"context"
	"reflect"
	"sync"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

// Directive binds a field, argument or input field directive. A has one exported field per
// argument, or is struct{} when the directive has no arguments.
func Directive[A any](name string, fn func(context.Context, any, graphql.Resolver, A) (any, error)) Binding {
	return func(b *builder) {
		def := b.e.Schema().Directives[name]
		t := reflect.TypeFor[A]()
		if b.directives == nil || def == nil || fn == nil || b.directives[name] || t.Kind() != reflect.Struct || t.NumField() != len(def.Arguments) {
			panic("runtime: invalid directive @" + name)
		}
		for _, location := range def.Locations {
			switch location {
			case ast.LocationFieldDefinition, ast.LocationArgumentDefinition, ast.LocationInputFieldDefinition, ast.LocationInputObject:
			default:
				panic("runtime: unsupported directive location " + string(location) + " for @" + name)
			}
		}
		b.directives[name] = true
		b.pending = append(b.pending, func(b *builder) {
			args := make([]tableimpl.Arg[*execution], len(def.Arguments))
			slots := make([]int, len(args))
			used := make([]bool, len(args))
			for i, arg := range def.Arguments {
				slot := fieldIndex(t, arg.Name)
				if used[slot] || t.Field(slot).Type != b.goType(arg.Type, true) {
					panic("runtime: incompatible argument @" + name + "." + arg.Name)
				}
				used[slot] = true
				slots[i] = slot
				args[i] = b.e.tables.DefaultArg(arg)
			}
			var d tableimpl.DirectiveDef[*execution]
			var zero A
			pool := sync.Pool{New: func() any { return new(A) }}
			d.Init(b.e.tables, name, args, func(ctx context.Context, _ *execution, obj any, next graphql.Resolver, values []any) (any, error) {
				if len(slots) == 0 {
					return fn(ctx, obj, next, zero)
				}
				tmp := pool.Get().(*A)
				v := reflect.ValueOf(tmp).Elem()
				for i, slot := range slots {
					if values[i] != nil {
						v.Field(slot).Set(reflect.ValueOf(values[i]))
					}
				}
				a := *tmp
				*tmp = zero
				pool.Put(tmp)
				return fn(ctx, obj, next, a)
			}, nil)
		})
	}
}

func (b *builder) checkDirectives(parent string, f *ast.FieldDefinition) {
	for _, d := range f.Directives {
		if b.entities[parent] != nil && (d.Name == "requires" || d.Name == "external") {
			continue
		}
		if d.Name != "deprecated" && !b.directives[d.Name] {
			panic("runtime: missing field directive @" + d.Name)
		}
	}
}

func (b *builder) checkInputDirectives(dirs ast.DirectiveList) {
	for _, d := range dirs {
		if d.Name != "deprecated" && !b.directives[d.Name] {
			panic("runtime: missing input directive @" + d.Name)
		}
	}
}

// CallArgumentDirectivesWithNull runs argument directives even when an
// argument is absent, matching gqlgen's call_argument_directives_with_null.
func CallArgumentDirectivesWithNull() Binding {
	return func(b *builder) { b.e.tables.ArgumentDirectivesWithNull = true }
}
