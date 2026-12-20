package tablemode_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/functions"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/models"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/resolvers"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/table"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
)

func delivery(t *testing.T, ex *executor.Executor, query string) ([]*graphql.Response, []string) {
	t.Helper()
	tr := &resolvers.Recording{}
	ctx := resolvers.WithRecording(graphql.StartOperationTrace(t.Context()), tr)
	op, errs := ex.CreateOperationContext(ctx, &graphql.RawParams{Query: query})
	require.Empty(t, errs, query)
	handler, ctx := ex.DispatchOperation(ctx, op)
	responses := collect(t, func() *graphql.Response { return handler(ctx) }, query)
	return responses, tr.Lines()
}

func TestSubscriptionDelivery(t *testing.T) {
	fn, tbl := functions.NewSchema(), table.NewSchema()
	for count := 0; count <= 5; count++ {
		for fail := 0; fail <= count; fail++ {
			for null := 0; null <= count; null++ {
				query := fmt.Sprintf("subscription { event:ticks(count:%d,failAt:%d,nullAt:%d) { n status:fail } }", count, fail, null)
				check := func(es graphql.ExecutableSchema) string {
					responses, _ := delivery(t, executor.New(es), query)
					require.Len(t, responses, count, query)
					for j, r := range responses {
						i := j + 1
						if i == null {
							require.Empty(t, r.Errors, query)
							require.JSONEq(t, `{"event":null}`, string(r.Data), query)
							continue
						}
						status := `"ok"`
						if i == fail {
							status = "null"
							require.Len(t, r.Errors, 1, query)
							// The current executor reports paths relative to the event.
							require.Equal(t, "status", r.Errors[0].Path.String(), query)
						} else {
							require.Empty(t, r.Errors, query)
						}
						require.JSONEq(t, fmt.Sprintf(`{"event":{"n":%d,"status":%s}}`, i, status), string(r.Data), query)
					}
					return marshal(t, responses, true)
				}
				require.Equal(t, check(fn), check(tbl), query)
			}
		}
	}
}

func TestDeferredDelivery(t *testing.T) {
	fn, tbl := functions.NewSchema(), table.NewSchema()
	for mask := 0; mask < 8; mask++ {
		query := `{ person: human(id:"1000") { id `
		var labels []string
		patches := map[string]string{}
		initial := map[string]any{"id": "1000"}
		for i, field := range []string{"friends", "starships", "friends"} {
			if mask&(1<<i) == 0 {
				continue
			}
			label := fmt.Sprintf("part%d", i)
			labels = append(labels, label)
			ids := `[{"id":"1002"},{"id":"2000"},{"id":"2001"}]`
			if field == "starships" {
				ids = `[{"id":"3000"},{"id":"3001"}]`
			}
			patches[label] = fmt.Sprintf(`{"f%d":%s}`, i, ids)
			initial[fmt.Sprintf("f%d", i)] = nil
			query += fmt.Sprintf(`... @defer(label:%q) { f%d:%s { id } } `, label, i, field)
		}
		query += "} }"
		check := func(es graphql.ExecutableSchema) string {
			rs, _ := delivery(t, executor.New(es), query)
			require.Len(t, rs, len(labels)+1, query)
			if len(labels) == 0 {
				require.Nil(t, rs[0].HasNext)
			}
			want, err := json.Marshal(map[string]any{"person": initial})
			require.NoError(t, err)
			require.JSONEq(t, string(want), string(rs[0].Data), query)
			var seen []string
			for _, r := range rs[1:] {
				require.Equal(t, "person", r.Path.String(), query)
				require.Empty(t, r.Errors, query)
				require.Contains(t, patches, r.Label)
				require.JSONEq(t, patches[r.Label], string(r.Data), query)
				seen = append(seen, r.Label)
			}
			require.ElementsMatch(t, labels, seen, query)
			return marshal(t, rs, false)
		}
		require.Equal(t, check(fn), check(tbl), query)
	}
}

func TestBatchDelivery(t *testing.T) {
	fn, tbl := functions.NewSchema(), table.NewSchema()
	const query = `{ ships:fleet { a:rating(scale:2) b:rating(scale:3) a:rating(scale:2) } }`
	for mask := 0; mask < 8; mask++ {
		var ships []*models.Starship
		var paths []string
		for i := 0; i < 3; i++ {
			ship := &models.Starship{ID: fmt.Sprint(i), Name: fmt.Sprint(i), LengthM: 100 * float64(i+1)}
			if mask&(1<<i) != 0 {
				ship.LengthM = -1
				paths = append(paths, fmt.Sprintf("ships[%d].a", i), fmt.Sprintf("ships[%d].b", i))
			}
			ships = append(ships, ship)
		}
		check := func(es graphql.ExecutableSchema) string {
			ex := executor.New(es)
			ex.AroundFields(func(ctx context.Context, next graphql.Resolver) (any, error) {
				if graphql.GetFieldContext(ctx).Field.Name == "fleet" {
					return ships, nil
				}
				return next(ctx)
			})
			rs, lines := delivery(t, ex, query)
			require.Len(t, rs, 1)
			require.Len(t, lines, 2)
			for _, line := range lines {
				require.Contains(t, line, "batch Starship.rating")
			}
			var got []string
			for _, e := range rs[0].Errors {
				got = append(got, e.Path.String())
			}
			require.ElementsMatch(t, paths, got)
			if mask == 0 {
				require.JSONEq(t, `{"ships":[{"a":2,"b":3},{"a":4,"b":6},{"a":6,"b":9}]}`, string(rs[0].Data))
			} else {
				require.JSONEq(t, `{"ships":null}`, string(rs[0].Data))
			}
			return marshal(t, rs, false)
		}
		require.Equal(t, check(fn), check(tbl))
	}
}

// Interleaved humans make the batch's local indices differ from response paths.
func TestBatchParentRemapping(t *testing.T) {
	const query = `{ hits:search(text:"x"){ __typename ... on Starship { score:rating } } }`
	for _, es := range []graphql.ExecutableSchema{functions.NewSchema(), table.NewSchema()} {
		ex := executor.New(es)
		ex.AroundFields(func(ctx context.Context, next graphql.Resolver) (any, error) {
			if graphql.GetFieldContext(ctx).Field.Name == "search" {
				return []models.SearchResult{
					&models.Human{},
					&models.Starship{ID: "a", LengthM: 100},
					&models.Human{},
					&models.Starship{ID: "b", Name: "bad", LengthM: -1},
				}, nil
			}
			return next(ctx)
		})
		rs, lines := delivery(t, ex, query)
		require.Len(t, rs, 1)
		require.Len(t, rs[0].Errors, 1)
		require.Equal(t, "hits[3].score", rs[0].Errors[0].Path.String())
		require.Equal(t, "bad has no rating", rs[0].Errors[0].Message)
		require.JSONEq(t, "null", string(rs[0].Data))
		require.Contains(t, lines, "batch Starship.rating objs=a,b scale=&int(5)")
	}
}
