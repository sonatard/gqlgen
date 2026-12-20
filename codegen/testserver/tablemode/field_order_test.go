package tablemode_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/functions"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/table"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
)

func TestFieldOrder(t *testing.T) {
	for name, schema := range map[string]graphql.ExecutableSchema{"functions": functions.NewSchema(), "table": table.NewSchema()} {
		t.Run(name, func(t *testing.T) {
			t.Run("query", func(t *testing.T) {
				const query = `query {
     b: nullChain @skip(if:true) { required }
     a: nullChain { required }
     ...More
     ... on Query { a: nullChain { optional } }
     hidden: nullChain @include(if:false) { required }
     c: nullChain { required }
    }
    fragment More on Query { b: nullChain @include(if:true) { optional } }`
				ex := executor.New(schema)
				// Release the middleware in reverse selection order. Timeout also
				// detects a missing field or a regression to serial execution.
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				done := map[string]chan struct{}{"b": make(chan struct{}), "c": make(chan struct{})}
				var mu sync.Mutex
				waitFor := map[string]chan struct{}{"a": done["b"], "b": done["c"]}
				var order []string
				ex.AroundRootFields(func(ctx context.Context, next graphql.RootResolver) graphql.Marshaler {
					alias := graphql.GetRootFieldContext(ctx).Field.Alias
					result := next(ctx)
					if wait := waitFor[alias]; wait != nil {
						select {
						case <-wait:
						case <-ctx.Done():
							return graphql.Null
						}
					}
					mu.Lock()
					defer mu.Unlock()
					order = append(order, alias)
					if ch := done[alias]; ch != nil {
						select {
						case <-ch:
						default:
							close(ch)
						}
					}
					return result
				})
				data := orderedResponse(t, ctx, ex, query)
				require.NoError(t, ctx.Err())
				require.Equal(t, []string{"c", "b", "a"}, order)
				require.Equal(t, `{"a":{"required":"root","optional":null},"b":{"optional":null},"c":{"required":"root"}}`, data)
			})
			t.Run("mutation", func(t *testing.T) {
				ex := executor.New(schema)
				var mu sync.Mutex
				var trace []string
				record := func(s string) { mu.Lock(); defer mu.Unlock(); trace = append(trace, s) }
				ex.AroundRootFields(func(ctx context.Context, next graphql.RootResolver) graphql.Marshaler {
					alias := graphql.GetRootFieldContext(ctx).Field.Alias
					record("root " + alias)
					defer record("end " + alias)
					return next(ctx)
				})
				ex.AroundFields(func(ctx context.Context, next graphql.Resolver) (any, error) {
					alias := graphql.GetFieldContext(ctx).Field.Alias
					record("field " + alias)
					defer record("return " + alias)
					return next(ctx)
				})
				data := orderedResponse(t, t.Context(), ex, `mutation { z:setRole(role:USER) a:setRole(role:ADMIN) z:setRole(role:USER) }`)
				require.Equal(t, `{"z":"USER","a":"ADMIN"}`, data)
				require.Equal(t, []string{"root z", "field z", "return z", "end z", "root a", "field a", "return a", "end a"}, trace)
			})
		})
	}
}

func orderedResponse(t *testing.T, ctx context.Context, ex *executor.Executor, query string) string {
	t.Helper()
	ctx = graphql.StartOperationTrace(ctx)
	op, errs := ex.CreateOperationContext(ctx, &graphql.RawParams{Query: query})
	require.Empty(t, errs)
	handler, ctx := ex.DispatchOperation(ctx, op)
	resp := handler(ctx)
	require.Empty(t, resp.Errors)
	return string(resp.Data)
}

// FuzzFieldSelection builds the expected response without CollectFields.
// The low bits choose an alias and child. Higher bits control directives.
func FuzzFieldSelection(f *testing.F) {
	fn, tbl := functions.NewSchema(), table.NewSchema()
	for _, seed := range [][]byte{nil, {0, 1, 4, 0}, {8, 2, 16, 4}, {3, 7, 6, 2, 1, 5, 0, 4}} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 24 {
			return
		}
		var query strings.Builder
		query.WriteString("{ ")
		var aliases []string
		children := map[string][]string{}
		for _, b := range data {
			alias := string(rune('a' + (b & 3)))
			child, value := "required", `"root"`
			if b&4 != 0 {
				child, value = "optional", "null"
			}
			skip, include := b&8 != 0, b&16 == 0
			fmt.Fprintf(&query, "%s:nullChain @skip(if:%t) @include(if:%t) { %s } ", alias, skip, include, child)
			if skip || !include {
				continue
			}
			if _, ok := children[alias]; !ok {
				aliases = append(aliases, alias)
			}
			pair := fmt.Sprintf("%q:%s", child, value)
			if !slices.Contains(children[alias], pair) {
				children[alias] = append(children[alias], pair)
			}
		}
		query.WriteString("__typename }")
		var fields []string
		for _, alias := range aliases {
			fields = append(fields, fmt.Sprintf("%q:{%s}", alias, strings.Join(children[alias], ",")))
		}
		fields = append(fields, `"__typename":"Query"`)
		want := "{" + strings.Join(fields, ",") + "}"
		for _, schema := range []graphql.ExecutableSchema{fn, tbl} {
			require.Equal(t, want, orderedResponse(t, t.Context(), executor.New(schema), query.String()), query.String())
		}
	})
}
