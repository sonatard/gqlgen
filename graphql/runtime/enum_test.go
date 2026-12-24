package runtime_test

import (
	"context"
	"fmt"
	"io"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime"
)

type status string

func (s status) MarshalGQL(w io.Writer) { graphql.MarshalString(string(s)).MarshalGQL(w) }
func (s *status) UnmarshalGQL(v any) error {
	if v != "OPEN" && v != "CLOSED" {
		return fmt.Errorf("invalid status %v", v)
	}
	*s = status(v.(string))
	return nil
}

func TestStoredEnumList(t *testing.T) {
	const sdl = `enum Status { OPEN CLOSED }
 type Ticket { history(first: Int = 1): [Status!]! }
 type Query { ticket(states: [Status!]!): Ticket! }`
	type ticket struct{ History []status }
	type args struct{ States []status }
	resolve := func(_ context.Context, a args) (*ticket, error) { return &ticket{History: a.States}, nil }
	es := runtime.MustNewExecutableSchema(sdl,
		runtime.Enum[status]("Status"),
		runtime.Object[ticket]("Ticket"),
		runtime.StoredField("Ticket", "history"),
		runtime.Query("ticket", resolve))
	e := executor.New(es)
	resp := request(t, e, "{ ticket(states:[OPEN,CLOSED]) { history(first:1) } }")
	require.Empty(t, resp.Errors)
	require.JSONEq(t, `{"ticket":{"history":["OPEN","CLOSED"]}}`, string(resp.Data))
	require.PanicsWithValue(t, "runtime: missing resolver Ticket.history", func() {
		schema := sdl
		runtime.MustNewExecutableSchema(
			schema,
			runtime.Enum[status]("Status"),
			runtime.Object[ticket]("Ticket"),
			runtime.Query("ticket", resolve),
		)
	})
}

func TestStoredFieldTypeMismatch(t *testing.T) {
	type ticket struct{ Label int }
	schema := "type Query { ticket: Ticket } type Ticket { label(prefix:String!):String! }"
	require.PanicsWithValue(t, "runtime: incompatible field Ticket.label", func() {
		runtime.MustNewExecutableSchema(
			schema,
			runtime.Object[ticket]("Ticket"),
			runtime.StoredField("Ticket", "label"),
			runtime.Query(
				"ticket",
				func(context.Context, struct{}) (*ticket, error) { return nil, nil },
			),
		)
	})
}
