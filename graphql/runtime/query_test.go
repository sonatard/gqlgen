package runtime_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/batchglobal/model"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/graphql/runtime/internal/table"
)

type root struct {
	users []*model.User
}

func (r root) Query() table.QueryResolver                   { return r }
func (r root) Users(context.Context) ([]*model.User, error) { return r.users, nil }

func listSchema(sdl, name string, r root) graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		sdl,
		runtime.Object[model.User]("User"),
		runtime.Query(
			name,
			func(ctx context.Context, _ struct{}) ([]*model.User, error) { return r.Users(ctx) },
		),
	)
}

func modes(users []*model.User) map[string]*executor.Executor {
	r := root{users: users}
	return map[string]*executor.Executor{
		"table":   executor.New(table.NewExecutableSchema(table.Config{Resolvers: r})),
		"runtime": executor.New(listSchema(table.SDL, "users", r)),
	}
}

func request(t testing.TB, e *executor.Executor, q string) *graphql.Response {
	ctx := graphql.StartOperationTrace(context.Background())
	op, errs := e.CreateOperationContext(ctx, &graphql.RawParams{Query: q})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	h, ctx := e.DispatchOperation(ctx, op)
	return h(ctx)
}

const query = "{ users { id name } }"

func TestList(t *testing.T) {
	for _, users := range [][]*model.User{nil, {{ID: "1", Name: "Alice"}}, {nil}} {
		m := modes(users)
		for _, q := range []string{query, "{ people: users { __typename name } }", "{ __type(name: \"User\") { name } }"} {
			want := request(t, m["table"], q)
			got := request(t, m["runtime"], q)
			require.Equal(t, want.Data, got.Data)
			require.Equal(t, want.Errors.Error(), got.Errors.Error())
		}
	}
}

func TestInvalidBinding(t *testing.T) {
	require.Panics(t, func() { listSchema(table.SDL, "missing", root{}) })
	require.Panics(t, func() {
		listSchema("type Query { users: User } type User { id: ID! }", "users", root{})
	})
}

func BenchmarkList(b *testing.B) {
	for _, n := range []int{1, 100, 1000} {
		users := make([]*model.User, n)
		for i := range users {
			users[i] = &model.User{ID: "1", Name: "Alice"}
		}
		m := modes(users)
		for _, name := range []string{"table", "runtime"} {
			b.Run(fmt.Sprintf("%d/mode=%s", n, name), func(b *testing.B) {
				e := m[name]
				b.ReportAllocs()
				for b.Loop() {
					if resp := request(b, e, query); len(resp.Errors) > 0 {
						b.Fatal(resp.Errors)
					}
				}
			})
		}
	}
}

func TestOptionalStringRejectsArguments(t *testing.T) {
	type item struct{}
	require.PanicsWithValue(t, "runtime: invalid optional method Item.label", func() {
		// Exercise startup validation for SDL supplied at runtime.
		sdl := "type Query { item: Item } type Item { label(lang: String): String }"
		runtime.MustNewExecutableSchema(
			sdl,
			runtime.Object[item]("Item"),
			runtime.Query(
				"item",
				func(context.Context, struct{}) (*item, error) { return nil, nil },
			),
			runtime.OptionalString(
				"Item",
				"label",
				func(*item) (string, bool) { return "", false },
			),
		)
	})
}
