package tablemode_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/functions"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/models"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/table"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
)

func TestObjectNullBubbling(t *testing.T) {
	fn, tbl := functions.NewSchema(), table.NewSchema()
	// Enumerate every combination of nullable and required edges through depth five.
	for depth := 0; depth <= 5; depth++ {
		for mask := 0; mask < 1<<depth; mask++ {
			for _, leaf := range []string{"required", "optional"} {
				node := &models.NullChain{}
				query, path := leaf, leaf
				var want any
				if leaf == "optional" {
					want = map[string]any{leaf: nil}
				}
				for i := 0; i < depth; i++ {
					parent := &models.NullChain{Optional: new("kept")}
					field := "child"
					if mask&(1<<i) != 0 {
						field = "requiredChild"
						parent.RequiredChild = node
					} else {
						parent.Child = node
					}
					if field == "child" || want != nil {
						want = map[string]any{"optional": "kept", "next": want}
					}
					node = parent
					query = fmt.Sprintf("optional next: %s { %s }", field, query)
					path = "next." + path
				}
				t.Run(fmt.Sprintf("%s/%d/%d", leaf, depth, mask), func(t *testing.T) {
					expected, err := json.Marshal(map[string]any{"root": want})
					require.NoError(t, err)
					runChain := func(es graphql.ExecutableSchema) string {
						ex := executor.New(es)
						ex.AroundFields(func(ctx context.Context, next graphql.Resolver) (any, error) {
							if graphql.GetFieldContext(ctx).Field.Name == "nullChain" {
								return node, nil
							}
							return next(ctx)
						})
						ctx := graphql.StartOperationTrace(t.Context())
						op, errs := ex.CreateOperationContext(ctx, &graphql.RawParams{Query: "{ root: nullChain { " + query + " } }"})
						require.Empty(t, errs)
						handler, ctx := ex.DispatchOperation(ctx, op)
						resp := handler(ctx)
						require.JSONEq(t, string(expected), string(resp.Data))
						if leaf == "required" {
							require.Len(t, resp.Errors, 1)
							require.Equal(t, "root."+path, resp.Errors[0].Path.String())
						} else {
							require.Empty(t, resp.Errors)
						}
						return marshal(t, []*graphql.Response{resp}, false)
					}
					require.Equal(t, runChain(fn), runChain(tbl))
				})
			}
		}
	}
}
