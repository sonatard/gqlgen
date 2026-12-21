// Package runtime experiments with building execution tables directly from SDL.
package runtime

import (
	"bytes"
	"context"
	"sync/atomic"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

type empty struct{}
type execution struct {
	*graphql.ExecutionContextState[empty, empty, empty]
}

func (e *execution) OpCtx() *graphql.OperationContext { return e.OperationContext }
func (e *execution) AddDeferred(n int32)              { atomic.AddInt32(&e.Deferred, n) }

type executable struct {
	subscription tableimpl.Object[*execution]
	tables       *tableimpl.Schema[*execution]
	state        graphql.ExecutableSchemaState[empty, empty, empty]
	mutation     tableimpl.Object[*execution]
	query        tableimpl.Object[*execution]
}

// MustListQuery binds a single argument-free query returning [T!]!.
func MustListQuery[T any](sdl, name string, resolve func(context.Context) ([]*T, error), bindings ...Binding) graphql.ExecutableSchema {
	if resolve == nil {
		panic("runtime: missing resolver")
	}
	return build[T](sdl, name, nil, func(ctx context.Context, _ map[string]any) ([]*T, error) { return resolve(ctx) }, bindings)
}

// MustListQueryWithArg binds a list query with one required scalar or input object.
func MustListQueryWithArg[T, A any](sdl, name string, resolve func(context.Context, A) ([]*T, error), bindings ...Binding) graphql.ExecutableSchema {
	if resolve == nil {
		panic("runtime: missing resolver")
	}
	var arg string
	bind := func(e *executable, f *ast.FieldDefinition) {
		arg = bindArgument[A](e, f)
	}
	return build[T](sdl, name, bind, func(ctx context.Context, args map[string]any) ([]*T, error) { return resolve(ctx, args[arg].(A)) }, bindings)
}

func build[T any](sdl, name string, bind func(*executable, *ast.FieldDefinition), resolve func(context.Context, map[string]any) ([]*T, error), bindings []Binding) graphql.ExecutableSchema {
	s := gqlparser.MustLoadSchema(&ast.Source{Input: sdl})
	if s.Query == nil || s.Mutation != nil || s.Subscription != nil {
		panic("runtime: expected a query and a resolver")
	}
	f := s.Query.Fields.ForName(name)
	// gqlparser adds __type and __schema to the query root.
	if f == nil || len(s.Query.Fields) != 3 || len(f.Directives) != 0 {
		panic("runtime: expected a single field " + name)
	}

	typ := f.Type
	if !typ.NonNull || typ.Elem == nil || !typ.Elem.NonNull || typ.Elem.Elem != nil || s.Types[typ.Name()].Kind != ast.Object || len(s.Types[typ.Name()].Directives) != 0 || len(s.Query.Directives) != 0 {
		panic("runtime: expected a [Object!]! field")
	}
	tables := tableimpl.NewSchema[*execution](s)
	e := &executable{tables: tables}
	e.state.SchemaData = s
	for _, arg := range f.Arguments {
		if len(arg.Directives) > 0 {
			panic("runtime: use MustNewExecutableSchema for argument directives")
		}
	}
	if bind != nil {
		bind(e, f)
	} else if len(f.Arguments) != 0 {
		panic("runtime: unexpected arguments")
	}
	b := builder{e: e, objects: map[string]any{typ.Name(): (**T)(nil)}, fields: make(map[string][]tableimpl.Field[*execution])}
	for _, register := range bindings {
		register(&b)
	}
	if len(b.pending) > 0 {
		panic("runtime: use MustNewExecutableSchema to register root fields")
	}
	obj := b.linkObjects(typ.Name())
	elem := tableimpl.MarshalObjectPtr[*execution, *T](typ.Elem.String(), obj)
	out := tableimpl.ListOut(elem, tableimpl.ListOptions{ElemNonNull: true})
	call := func(ctx context.Context, ec *execution, _ any, index int, args map[string]any) (any, error) {
		switch index {
		case 0:
			return resolve(ctx, args)
		case 1:
			return ec.IntrospectType(args["name"].(string))
		case 2:
			return ec.IntrospectSchema()
		default:
			return nil, tableimpl.NoField(index)
		}
	}
	e.query.InitSparseResolvers(tables, s.Query.Name, call, nil, []tableimpl.Field[*execution]{
		{Name: name, Out: out}, {Name: "__type", IsMethod: true}, {Name: "__schema", IsMethod: true},
	})
	tables.Link()
	return e
}

func (e *executable) Schema() *ast.Schema { return e.state.SchemaData }
func (e *executable) Complexity(context.Context, string, string, int, map[string]any) (int, bool) {
	return 0, false
}
func (e *executable) Exec(ctx context.Context) graphql.ResponseHandler {
	op := graphql.GetOperationContext(ctx)
	ec := &execution{graphql.NewExecutionContextState(op, &e.state, e.Schema(), nil)}
	if op.Operation.Operation == ast.Subscription {
		next := e.subscription.Subscribe(ctx, ec, op.Operation.SelectionSet)
		if next == nil {
			return func(context.Context) *graphql.Response { return nil }
		}
		var buf bytes.Buffer
		return func(ctx context.Context) *graphql.Response {
			m := next(ctx)
			if m == nil {
				return nil
			}
			buf.Reset()
			m.MarshalGQL(&buf)
			return &graphql.Response{Data: buf.Bytes()}
		}
	}
	ec.BindDeferred(ctx)
	first := true
	return func(ctx context.Context) *graphql.Response {
		var r graphql.Response
		var data graphql.Marshaler
		if first {
			first = false
			ctx = graphql.WithLazyInputUnmarshalerIndex(ctx, func() *graphql.InputUnmarshalerIndex {
				return graphql.NewInputUnmarshalerIndex(e.tables.InputUnmarshalers(ec)...)
			})
			root := &e.query
			if op.Operation.Operation == ast.Mutation {
				root = &e.mutation
			}
			data = root.MarshalOperation(ctx, ec, op.Operation.SelectionSet)
		} else {
			result, ok := ec.NextDeferredResult(ctx)
			if !ok {
				return nil
			}
			data = result.Result
			r.Path, r.Label, r.Errors = result.Path, result.Label, result.Errors
		}
		var buf bytes.Buffer
		data.MarshalGQL(&buf)
		r.Data = buf.Bytes()
		if atomic.LoadInt32(&ec.Deferred) > 0 {
			next := ec.HasNextDeferred()
			r.HasNext = &next
		}
		return &r
	}
}
