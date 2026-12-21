// Package runtime experiments with building execution tables directly from SDL.
package runtime

import (
	"bytes"
	"context"
	"sync/atomic"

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
