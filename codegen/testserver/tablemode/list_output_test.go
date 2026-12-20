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

func FuzzListOutput(f *testing.F) {
	for _, seed := range [][]byte{nil, {0}, {1}, {2, 4, 0, 6}, {2, 4, 6, 1}, {1, 0, 3, 5}, {0, 2, 0, 4}} {
		f.Add(seed)
	}
	fn, tbl := functions.NewSchema(), table.NewSchema()
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 32 {
			return
		}
		// Zero starts a new row. Odd bytes insert a null at the current index.
		var flat []*models.Starship
		var rows [][]*models.Starship
		var singlePaths, nestedPaths []string
		for i, b := range data {
			if len(rows) == 0 || b == 0 {
				rows = append(rows, nil)
			}
			if b == 0 {
				continue
			}
			r := len(rows) - 1
			var ship *models.Starship
			if b%2 == 0 {
				ship = &models.Starship{ID: fmt.Sprint(i)}
			} else {
				singlePaths = append(singlePaths, fmt.Sprintf("out[%d]", len(flat)))
				nestedPaths = append(nestedPaths, fmt.Sprintf("out[%d][%d]", r, len(rows[r])))
			}
			flat = append(flat, ship)
			rows[r] = append(rows[r], ship)
		}
		for _, field := range []string{"fleet", "fleets"} {
			paths := singlePaths
			if field == "fleets" {
				paths = nestedPaths
			}
			// Build the expected JSON independently of either GraphQL marshaler.
			type item struct {
				ID string `json:"id"`
			}
			items := func(ships []*models.Starship) []item {
				out := make([]item, len(ships))
				for i, ship := range ships {
					out[i].ID = ship.ID
				}
				return out
			}
			var value any
			if len(paths) == 0 {
				if field == "fleets" {
					matrix := make([][]item, len(rows))
					for i, row := range rows {
						matrix[i] = items(row)
					}
					value = matrix
				} else if flat != nil {
					value = items(flat)
				}
			}
			want, err := json.Marshal(map[string]any{"out": value})
			require.NoError(t, err)
			if field == "fleets" && len(paths) > 0 {
				want = []byte("null")
			}
			runList := func(es graphql.ExecutableSchema) string {
				ex := executor.New(es)
				ex.AroundFields(func(ctx context.Context, next graphql.Resolver) (any, error) {
					if graphql.GetFieldContext(ctx).Field.Name == field {
						if field == "fleets" {
							return rows, nil
						}
						return flat, nil
					}
					return next(ctx)
				})
				ctx := graphql.StartOperationTrace(t.Context())
				op, errs := ex.CreateOperationContext(ctx, &graphql.RawParams{Query: "{ out: " + field + " { id } }"})
				require.Empty(t, errs)
				handler, ctx := ex.DispatchOperation(ctx, op)
				resp := handler(ctx)
				var got []string
				for _, e := range resp.Errors {
					got = append(got, e.Path.String())
				}
				require.ElementsMatch(t, paths, got, field)
				require.JSONEq(t, string(want), string(resp.Data), field)
				return marshal(t, []*graphql.Response{resp}, false)
			}
			require.Equal(t, runList(fn), runList(tbl), field)
		}
	})
}
