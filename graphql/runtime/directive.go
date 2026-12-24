package runtime

import (
	"context"
	"reflect"
	"slices"
	"sync"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime/internal/directives"
	"github.com/99designs/gqlgen/graphql/runtime/internal/subgraph"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

// Directive binds a field, argument or input field directive. A has one exported field per
// argument, or is struct{} when the directive has no arguments.
func Directive[A any](
	name string,
	fn func(context.Context, any, graphql.Resolver, A) (any, error),
) Binding {
	return bindDirective(name, fn, false)
}

// ExecutableDirective binds directives written on operations and selected fields.
func ExecutableDirective[A any](
	name string,
	fn func(context.Context, any, graphql.Resolver, A) (any, error),
) Binding {
	return bindDirective(name, fn, true)
}

func bindDirective[A any](
	name string,
	fn func(context.Context, any, graphql.Resolver, A) (any, error),
	executable bool,
) Binding {
	return func(b *builder) {
		def := b.e.Schema().Directives[name]
		t := reflect.TypeFor[A]()
		if b.directives == nil || def == nil || fn == nil || b.directives[name] ||
			t.Kind() != reflect.Struct ||
			t.NumField() != len(def.Arguments) {
			panic("runtime: invalid directive @" + name)
		}
		if executable {
			if directives.UnsupportedExecutable(def) != "" {
				panic("runtime: unsupported executable directive @" + name)
			}
			if slices.Contains(def.Locations, ast.LocationField) {
				b.e.tables.FieldDirectives = true
			}
		} else if location := directives.Unsupported(def); location != "" {
			panic("runtime: unsupported directive location " + string(location) + " for @" + name)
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
			pool := sync.Pool{New: func() any { return newArgumentFrame(t, slots) }}
			d.Init(
				b.e.tables,
				name,
				args,
				func(ctx context.Context, _ *execution, obj any, next graphql.Resolver, values []any) (any, error) {
					if len(slots) == 0 {
						return fn(ctx, obj, next, zero)
					}
					frame := pool.Get().(*argumentFrame)
					for i, x := range values {
						if x != nil {
							frame.set[i](x)
						}
					}
					tmp := frame.ptr.(*A)
					a := *tmp
					*tmp = zero
					pool.Put(frame)
					return fn(ctx, obj, next, a)
				},
				nil,
			)
		})
	}
}

func (b *builder) checkDirectives(parent string, f *ast.FieldDefinition) {
	for _, d := range f.Directives {
		if g, ok := directives.ParseGoField(
			d,
		); ok && !b.directives[d.Name] &&
			(g.Batch || g.Type == "" || b.objects[parent] != nil) {
			if !g.Batch && !g.ForceResolver {
				continue
			}
			var resolver, batch bool
			for _, field := range b.fields[parent] {
				if field.Name == f.Name {
					batch = field.ResolveBatch != nil
					resolver = field.Resolve != nil || batch
					break
				}
			}
			key := parent + "." + f.Name
			if g.Batch {
				s := b.e.Schema()
				msg := directives.BatchError(s, s.Types[parent], key, batch, b.batchRefs[key])
				if msg != "" {
					panic("runtime: " + msg)
				}
			} else if !resolver {
				panic("runtime: missing resolver " + key)
			}
			continue
		}
		if d.Name == "subscriptionContext" &&
			b.e.Schema().Subscription == b.e.Schema().Types[parent] {
			continue
		}
		if (b.entities[parent] != nil || b.multi[parent] != nil) &&
			subgraph.EntityDirective(d.Name) {
			continue
		}
		if d.Name != "deprecated" && !b.directives[d.Name] {
			panic("runtime: missing field directive @" + d.Name)
		}
	}
}

func (b *builder) checkTypeDirectives(def *ast.Definition) {
	for _, d := range def.Directives {
		if b.entities != nil && (d.Name == "key" || d.Name == "entityResolver") {
			continue
		}
		if !b.directives[d.Name] {
			panic("runtime: missing type directive @" + d.Name + " on " + def.Name)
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

func (b *builder) checkInputFieldDirectives(parent string, f *ast.FieldDefinition) {
	for _, d := range f.Directives {
		if g, ok := directives.ParseGoField(d); ok && !b.directives[d.Name] {
			if g.Batch {
				panic("runtime: batch resolver is not supported for " + parent + "." + f.Name)
			}
			if _, bound := b.inputResolvers[f]; g.ForceResolver && !bound {
				panic("runtime: missing input resolver " + parent + "." + f.Name)
			}
			continue
		}
		b.checkInputDirectives(ast.DirectiveList{d})
	}
}

// CallArgumentDirectivesWithNull runs argument directives even when an
// argument is absent, matching gqlgen's call_argument_directives_with_null.
func CallArgumentDirectivesWithNull() Binding {
	return func(b *builder) { b.e.tables.ArgumentDirectivesWithNull = true }
}

// MissingDirective explicitly preserves the generated error for an unconfigured directive.
func MissingDirective(name string) Binding {
	return func(b *builder) {
		if b.e.Schema().Directives[name] == nil || b.directives[name] {
			panic("runtime: invalid directive @" + name)
		}
		b.directives[name] = true
		b.pending = append(b.pending, func(b *builder) {
			var args []tableimpl.Arg[*execution]
			for _, a := range b.e.Schema().Directives[name].Arguments {
				args = append(args, b.e.tables.DefaultArg(a))
			}
			var d tableimpl.DirectiveDef[*execution]
			d.Init(
				b.e.tables,
				name,
				args,
				func(context.Context, *execution, any, graphql.Resolver, []any) (any, error) { panic("unreachable") },
				func(*execution) bool { return false },
			)
		})
	}
}
