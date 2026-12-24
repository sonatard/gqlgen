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

type (
	empty     struct{}
	execution struct {
		*graphql.ExecutionContextState[empty, empty, empty]
	}
)

func (e *execution) OpCtx() *graphql.OperationContext { return e.OperationContext }
func (e *execution) AddDeferred(n int32)              { atomic.AddInt32(&e.Deferred, n) }

type executable struct {
	complexities tableimpl.Complexities
	complexityEC *execution
	subscription tableimpl.Object[*execution]
	tables       *tableimpl.Schema[*execution]
	state        graphql.ExecutableSchemaState[empty, empty, empty]
	mutation     tableimpl.Object[*execution]
	query        tableimpl.Object[*execution]
}

func (e *executable) Schema() *ast.Schema { return e.state.SchemaData }

// Complexity registers a pointer to the struct of per-type field complexity functions.
func Complexity(root any) Binding {
	return func(b *builder) {
		b.complexity = root
	}
}

func (e *executable) Complexity(
	ctx context.Context,
	parent, name string,
	child int,
	args map[string]any,
) (int, bool) {
	if e.complexityEC != nil {
		return e.tables.Complexity(ctx, e.complexityEC, e.complexities, parent, name, child, args)
	}
	return 0, false
}

// Only opt into event-aware dispatch when the schema has a marked field.
// Plain subscriptions keep their existing response middleware ordering.
type eventExecutable struct{ *executable }

func (e *eventExecutable) ExecWithEventContext(
	ctx context.Context,
) graphql.ResponseHandlerWithContext {
	op := graphql.GetOperationContext(ctx)
	if op.Operation.Operation != ast.Subscription {
		return func(ctx context.Context) (context.Context, *graphql.Response) {
			return ctx, graphql.ErrorResponse(
				ctx,
				"ExecWithEventContext only handles subscriptions",
			)
		}
	}
	ec := &execution{graphql.NewExecutionContextState(op, &e.state, e.Schema(), nil)}
	ec.BindDeferred(ctx)
	resolve := func(ctx context.Context) func(context.Context) (context.Context, graphql.Marshaler) {
		return e.subscription.SubscribeWithEventContext(ctx, ec, op.Operation.SelectionSet)
	}
	var next func(context.Context) (context.Context, graphql.Marshaler)
	if len(op.Operation.Directives) == 0 {
		next = resolve(ctx)
	} else {
		next = applyOperation(ctx, e.executable, ec, resolve, graphql.NullEventStream())
	}
	if next == nil {
		return func(ctx context.Context) (context.Context, *graphql.Response) { return ctx, nil }
	}
	return graphql.SubscriptionEventResponseHandler(next)
}

func (e *executable) Exec(ctx context.Context) graphql.ResponseHandler {
	op := graphql.GetOperationContext(ctx)
	ec := &execution{graphql.NewExecutionContextState(op, &e.state, e.Schema(), nil)}
	if op.Operation.Operation == ast.Subscription {
		var next func(context.Context) graphql.Marshaler
		if len(op.Operation.Directives) == 0 {
			next = e.subscription.Subscribe(ctx, ec, op.Operation.SelectionSet)
		} else {
			next = applyOperation(
				ctx,
				e,
				ec,
				func(ctx context.Context) func(context.Context) graphql.Marshaler {
					return e.subscription.Subscribe(ctx, ec, op.Operation.SelectionSet)
				},
				graphql.NullStream(),
			)
		}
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
			if len(op.Operation.Directives) == 0 {
				data = root.MarshalOperation(ctx, ec, op.Operation.SelectionSet)
			} else {
				data = applyOperation(ctx, e, ec, func(ctx context.Context) graphql.Marshaler {
					return root.MarshalOperation(ctx, ec, op.Operation.SelectionSet)
				}, graphql.Marshaler(graphql.Null))
			}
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

func applyOperation[T any](
	ctx context.Context,
	e *executable,
	ec *execution,
	resolve func(context.Context) T,
	fallback T,
) T {
	op := ec.OpCtx().Operation
	next := e.tables.WrapExecutable(
		ec,
		op,
		op.Directives,
		func(ctx context.Context) (any, error) { return resolve(ctx), nil },
	)
	v, err := next(ctx)
	if err != nil {
		ec.Error(ctx, err)
		return fallback
	}
	data, ok := v.(T)
	if !ok {
		graphql.AddErrorf(ctx, "unexpected type %T from directive, should be graphql.Marshaler", v)
		return fallback
	}
	return data
}
