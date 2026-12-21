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
	tables *tableimpl.Schema[*execution]
	state  graphql.ExecutableSchemaState[empty, empty, empty]
	query  tableimpl.Object[*execution]
}

// MustListQuery binds a single argument-free query returning [T!]!.
// T must be a struct with directly readable scalar fields.
func MustListQuery[T any](sdl, name string, resolve func(context.Context) ([]*T, error)) graphql.ExecutableSchema {
	s := gqlparser.MustLoadSchema(&ast.Source{Input: sdl})
	if s.Query == nil || s.Mutation != nil || s.Subscription != nil || resolve == nil {
		panic("runtime: expected a query and a resolver")
	}
	f := s.Query.Fields.ForName(name)
	// gqlparser adds __type and __schema to the query root.
	if f == nil || len(s.Query.Fields) != 3 || len(f.Directives) != 0 {
		panic("runtime: expected a single field " + name)
	}

	typ := f.Type
	if len(f.Arguments) != 0 || !typ.NonNull || typ.Elem == nil || !typ.Elem.NonNull || typ.Elem.Elem != nil || s.Types[typ.Name()].Kind != ast.Object || len(s.Types[typ.Name()].Directives) != 0 || len(s.Query.Directives) != 0 {
		panic("runtime: expected an argument-free [Object!]! field")
	}
	for _, field := range s.Types[typ.Name()].Fields {
		if len(field.Directives) != 0 || len(field.Arguments) != 0 || field.Type.Elem != nil || s.Types[field.Type.Name()].Kind != ast.Scalar {
			panic("runtime: expected a scalar field " + field.Name)
		}
	}
	tables := tableimpl.NewSchema[*execution](s)
	var obj tableimpl.Object[*execution]
	obj.InitSparse(tables, typ.Name(), nil, (**T)(nil), nil)
	elem := tableimpl.MarshalObjectPtr[*execution, *T](typ.Elem.String(), &obj)
	out := tableimpl.ListOut(elem, tableimpl.ListOptions{ElemNonNull: true})
	e := &executable{tables: tables}
	e.state.SchemaData = s
	call := func(ctx context.Context, ec *execution, _ any, index int, args map[string]any) (any, error) {
		switch index {
		case 0:
			return resolve(ctx)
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
			data = e.query.MarshalOperation(ctx, ec, op.Operation.SelectionSet)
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
