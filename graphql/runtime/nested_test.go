package runtime_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/graphql/runtime/internal/model"
	"github.com/99designs/gqlgen/graphql/runtime/internal/nested"
)

type nestedRoot struct{ users []*model.User }

func (r *nestedRoot) Query() nested.QueryResolver { return r }

func (r *nestedRoot) User() nested.UserResolver { return r }

func (r *nestedRoot) Users(_ context.Context, f model.Filter) ([]*model.User, error) {
	if f.Limit < 0 {
		return nil, errors.New("negative limit")
	}
	users := r.users[:min(len(r.users), f.Limit)]
	for _, u := range users {
		if !strings.HasPrefix(u.Name, f.Prefix) {
			return nil, nil
		}
	}
	return users, nil
}

func (r *nestedRoot) Label(_ context.Context, u *model.User, prefix string) (string, error) {
	if prefix == "!" {
		return "", errors.New("invalid prefix")
	}
	return prefix + u.Name, nil
}

func nestedModes(n int) map[string]*executor.Executor {
	r := &nestedRoot{}
	for i := range n {
		u := &model.User{ID: "1", Name: "Alice"}
		if i%2 == 0 {
			u.Profile = &model.Profile{City: "Tokyo"}
		}
		r.users = append(r.users, u)
	}
	return map[string]*executor.Executor{
		"table": executor.New(nested.NewExecutableSchema(nested.Config{Resolvers: r})),
		"runtime": executor.New(
			runtime.MustNewExecutableSchema(
				nested.SDL,
				runtime.Object[model.User]("User"),
				runtime.Input[model.Filter]("Filter"),
				runtime.Query(
					"users",
					func(ctx context.Context, a struct{ Filter model.Filter }) ([]*model.User, error) {
						return r.Users(ctx, a.Filter)
					},
				),
				runtime.Object[model.Profile]("Profile"),
				runtime.Field("User", "label", r.Label),
			),
		),
	}
}

const nestedQuery = `{ users(filter:{prefix:"A",limit:1000}) { id name profile { city } label(prefix:"Hi ") } }`

func TestNested(t *testing.T) {
	m := nestedModes(2)
	for _, q := range []string{
		nestedQuery,
		`{ users(filter:{prefix:"A"}) { profile { city } } }`,
		`{ users(filter:{prefix:"B"}) { id } }`,
		`{ users(filter:{prefix:"A",limit:-1}) { id } }`,
		`{ users(filter:{prefix:"A",limit:1}) { label(prefix:"!") } }`,
		`query($f: Filter!){ users(filter:$f) { title: label(prefix:"Ms ") } }`,
	} {
		run := func(mode string) *graphql.Response {
			params := &graphql.RawParams{Query: q}
			if strings.Contains(q, "$f") {
				params.Variables = map[string]any{"f": map[string]any{"prefix": "A", "limit": 1}}
			}
			ctx := graphql.StartOperationTrace(context.Background())
			op, errs := m[mode].CreateOperationContext(ctx, params)
			require.Empty(t, errs)
			h, ctx := m[mode].DispatchOperation(ctx, op)
			return h(ctx)
		}
		want, got := run("table"), run("runtime")
		require.Equal(t, string(want.Data), string(got.Data), q)
		require.Equal(t, want.Errors.Error(), got.Errors.Error(), q)
	}
}

func BenchmarkNested(b *testing.B) {
	for _, n := range []int{1, 100, 1000} {
		m := nestedModes(n)
		for _, mode := range []string{"table", "runtime"} {
			b.Run(fmt.Sprintf("%d/mode=%s", n, mode), func(b *testing.B) {
				e := m[mode]
				b.ReportAllocs()
				for b.Loop() {
					if resp := request(b, e, nestedQuery); len(resp.Errors) > 0 {
						b.Fatal(resp.Errors)
					}
				}
			})
		}
	}
}

func TestScalarArgument(t *testing.T) {
	sdl := "type Query { users(limit: Int!): [User!]! } type User { id: ID! }"
	resolve := func(_ context.Context, a struct{ Limit int }) ([]*model.User, error) {
		return []*model.User{{ID: strconv.Itoa(a.Limit)}}, nil
	}
	e := executor.New(
		runtime.MustNewExecutableSchema(
			sdl,
			runtime.Object[model.User]("User"),
			runtime.Query("users", resolve),
		),
	)
	resp := request(t, e, "{ users(limit: 7) { id } }")
	require.Empty(t, resp.Errors)
	require.JSONEq(t, `{"users":[{"id":"7"}]}`, string(resp.Data))
	require.Panics(t, func() {
		runtime.MustNewExecutableSchema(
			sdl,
			runtime.Object[model.User]("User"),
			runtime.Query(
				"users",
				func(context.Context, struct{ Limit string }) ([]*model.User, error) { return nil, nil },
			),
		)
	})
}

func TestMissingFieldResolver(t *testing.T) {
	r := &nestedRoot{}
	require.PanicsWithValue(t, "runtime: missing resolver User.label", func() {
		runtime.MustNewExecutableSchema(
			nested.SDL,
			runtime.Object[model.User]("User"),
			runtime.Input[model.Filter]("Filter"),
			runtime.Query(
				"users",
				func(ctx context.Context, a struct{ Filter model.Filter }) ([]*model.User, error) {
					return r.Users(ctx, a.Filter)
				},
			),
			runtime.Object[model.Profile]("Profile"),
		)
	})
}
