package runtime_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/graphql/runtime/internal/operations"
)

func (r *operationsRoot) Subscription() operations.SubscriptionResolver { return r }
func (r *operationsRoot) Ticks(_ context.Context, count int) (<-chan int, error) {
	if count == -2 {
		return nil, errors.New("subscription failed")
	}
	if count < 0 {
		return make(chan int), nil
	}
	ch := make(chan int, count)
	for i := range count {
		ch <- i
	}
	close(ch)
	return ch, nil
}

func subscribe(
	t testing.TB,
	e *executor.Executor,
	count int,
) (graphql.ResponseHandler, context.Context) {
	ctx := graphql.StartOperationTrace(context.Background())
	op, errs := e.CreateOperationContext(
		ctx,
		&graphql.RawParams{Query: fmt.Sprintf("subscription { n:ticks(count:%d) }", count)},
	)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	return e.DispatchOperation(ctx, op)
}

func TestSubscription(t *testing.T) {
	for mode, e := range operationModes() {
		t.Run(mode, func(t *testing.T) {
			next, ctx := subscribe(t, e, 3)
			for i := range 3 {
				resp := next(ctx)
				require.NotNil(t, resp)
				require.Empty(t, resp.Errors)
				require.JSONEq(t, fmt.Sprintf(`{"n":%d}`, i), string(resp.Data))
			}
			require.Nil(t, next(ctx))
			next, ctx = subscribe(t, e, 0)
			require.Nil(t, next(ctx))
			next, ctx = subscribe(t, e, -1)
			ctx, cancel := context.WithCancel(ctx)
			cancel()
			done := make(chan *graphql.Response, 1)
			go func() { done <- next(ctx) }()
			select {
			case resp := <-done:
				require.Nil(t, resp)
			case <-time.After(time.Second):
				t.Fatal("subscription ignored cancellation")
			}
		})
	}
}

func BenchmarkSubscription(b *testing.B) {
	m := operationModes()
	for _, mode := range []string{"table", "runtime"} {
		b.Run("mode="+mode, func(b *testing.B) {
			e := m[mode]
			b.ReportAllocs()
			for b.Loop() {
				next, ctx := subscribe(b, e, 100)
				for range 100 {
					if resp := next(ctx); resp == nil || len(resp.Errors) > 0 {
						b.Fatal(resp)
					}
				}
				if next(ctx) != nil {
					b.Fatal("unexpected event")
				}
			}
		})
	}
}

func TestSubscriptionFailure(t *testing.T) {
	for mode, e := range operationModes() {
		t.Run(mode, func(t *testing.T) {
			next, ctx := subscribe(t, e, -2)
			resp := next(ctx)
			require.NotNil(t, resp)
			require.Contains(t, resp.Errors.Error(), "subscription failed")
		})
	}
}

func TestEventSubscription(t *testing.T) {
	type key struct{}
	type args struct{ Count int }
	es := runtime.MustNewExecutableSchema(
		`
 directive @subscriptionContext on FIELD_DEFINITION
 type Subscription { ticks(count:Int!): Int! @subscriptionContext plain: Int! }`,
		runtime.EventSubscription(
			"ticks",
			func(ctx context.Context, a args) (<-chan graphql.Event[int], error) {
				if a.Count < 0 {
					return nil, errors.New("bad count")
				}
				ch := make(chan graphql.Event[int], a.Count)
				for i := range a.Count {
					ev := graphql.Event[int]{Value: i}
					if i%2 == 0 {
						ev.Context = context.WithValue(ctx, key{}, i)
					}
					ch <- ev
				}
				close(ch)
				return ch, nil
			},
		),
		runtime.Subscription("plain", func(context.Context, struct{}) (<-chan int, error) {
			ch := make(chan int, 1)
			ch <- 42
			close(ch)
			return ch, nil
		}),
	)
	require.Implements(t, (*graphql.ExecutableSchemaWithEventContext)(nil), es)
	e := executor.New(es)
	var seen []any
	e.AroundResponses(func(ctx context.Context, next graphql.ResponseHandler) *graphql.Response {
		seen = append(seen, ctx.Value(key{}))
		return next(ctx)
	})
	next, ctx := subscribe(t, e, 3)
	for i := range 3 {
		resp := next(ctx)
		require.NotNil(t, resp)
		require.Empty(t, resp.Errors)
		require.JSONEq(t, fmt.Sprintf(`{"n":%d}`, i), string(resp.Data))
	}
	require.Nil(t, next(ctx))
	require.Equal(t, []any{0, nil, 2}, seen)
	op, errs := e.CreateOperationContext(ctx, &graphql.RawParams{Query: "subscription { plain }"})
	require.Empty(t, errs)
	next, ctx = e.DispatchOperation(ctx, op)
	require.JSONEq(t, `{"plain":42}`, string(next(ctx).Data))
	require.Nil(t, next(ctx))
	require.Equal(t, []any{0, nil, 2, nil}, seen)
	next, ctx = subscribe(t, e, -1)
	require.Contains(t, next(ctx).Errors.Error(), "bad count")
}
