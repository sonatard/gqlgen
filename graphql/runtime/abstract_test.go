package runtime_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/graphql/runtime/internal/abstract"
	"github.com/99designs/gqlgen/graphql/runtime/internal/model"
)

type library struct {
	items  []model.Result
	denied bool
}

func (r *library) Query() abstract.QueryResolver { return r }
func (r *library) Node(_ context.Context, id string) (model.Node, error) {
	switch id {
	case "1":
		return r.items[0].(model.Node), nil
	case "2":
		return r.items[1].(model.Node), nil
	default:
		return nil, nil
	}
}

func (r *library) Search(
	context.Context,
) ([]model.Result, error) {
	return r.items, nil
}
func (r *library) Echo(_ context.Context, c *model.Code) (*model.Code, error) { return c, nil }

func decorate(
	ctx context.Context,
	_ any,
	next graphql.Resolver,
	prefix string,
	enabled bool,
) (any, error) {
	v, err := next(ctx)
	if err != nil || !enabled {
		return v, err
	}
	return prefix + v.(string), nil
}

func (r *library) guard(ctx context.Context, _ any, next graphql.Resolver) (any, error) {
	if r.denied {
		return nil, errors.New("access denied")
	}
	return next(ctx)
}

type decoration struct {
	Enabled bool
	Prefix  string
}

func libraryModes(n int, denied bool) map[string]*executor.Executor {
	r := &library{denied: denied}
	for range n {
		r.items = append(
			r.items,
			&model.Book{ID: "1", Title: "Go", Code: "abc"},
			&model.Author{ID: "2", Name: "Ann"},
		)
	}
	e := runtime.MustNewExecutableSchema(
		abstract.SDL,
		runtime.Interface[model.Node]("Node"),
		runtime.Union[model.Result]("Result"),
		runtime.Object[model.Book]("Book"),
		runtime.Object[model.Author]("Author"),
		runtime.Scalar[model.Code]("Code"),
		runtime.Query(
			"node",
			func(ctx context.Context, a struct{ ID string }) (model.Node, error) { return r.Node(ctx, a.ID) },
		),
		runtime.Query(
			"search",
			func(ctx context.Context, _ struct{}) ([]model.Result, error) { return r.Search(ctx) },
		),
		runtime.Query(
			"echo",
			func(ctx context.Context, a struct{ Code *model.Code }) (*model.Code, error) {
				return r.Echo(ctx, a.Code)
			},
		),
		runtime.Directive(
			"decorate",
			func(ctx context.Context, obj any, next graphql.Resolver, a decoration) (any, error) {
				return decorate(ctx, obj, next, a.Prefix, a.Enabled)
			},
		),
		runtime.Directive(
			"require",
			func(ctx context.Context, obj any, next graphql.Resolver, _ struct{}) (any, error) {
				return r.guard(ctx, obj, next)
			},
		),
	)
	return map[string]*executor.Executor{
		"runtime": executor.New(e),
		"table": executor.New(
			abstract.NewExecutableSchema(
				abstract.Config{
					Resolvers:  r,
					Directives: abstract.DirectiveRoot{Decorate: decorate, Require: r.guard},
				},
			),
		),
	}
}

const (
	search = `{search{__typename ... on Book { title code } ... on Author { name } }}`
	nodes  = `{a:node(id:"1"){id ... on Book{title}} b:node(id:"2"){id ... on Author{name}} c:node(id:"3"){id}}`
)

func TestAbstract(t *testing.T) {
	for _, tc := range []struct {
		q      string
		denied bool
		data   string
		fail   bool
	}{
		{search, false, `{"search":[{"__typename":"Book","title":">Go","code":"ABC"},{"__typename":"Author","name":"by Ann"}]}`, false},
		{nodes, false, `{"a":{"id":"1","title":">Go"},"b":{"id":"2","name":"by Ann"},"c":null}`, false},
		{`{echo(code:"xyz") a:echo(code:null) b:echo}`, false, `{"echo":"XYZ","a":null,"b":null}`, false},
		{`{echo(code:"")}`, false, `{"echo":null}`, true},
		{search, true, `null`, true},
	} {
		m := libraryModes(1, tc.denied)
		want, got := request(t, m["table"], tc.q), request(t, m["runtime"], tc.q)
		require.Equal(t, want.Errors.Error(), got.Errors.Error(), tc.q)
		require.Equal(t, tc.fail, len(got.Errors) > 0, tc.q)
		require.Equal(t, string(want.Data), string(got.Data), tc.q)
		require.JSONEq(t, tc.data, string(got.Data), tc.q)
	}
}

func BenchmarkAbstract(b *testing.B) {
	for _, n := range []int{1, 50, 500} {
		m := libraryModes(n, false)
		for _, mode := range []string{"table", "runtime"} {
			b.Run(fmt.Sprintf("%d/mode=%s", 2*n, mode), func(b *testing.B) {
				e := m[mode]
				b.ReportAllocs()
				for b.Loop() {
					if resp := request(b, e, search); len(resp.Errors) > 0 {
						b.Fatal(resp.Errors)
					}
				}
			})
		}
	}
}

func TestAbstractRegistrationErrors(t *testing.T) {
	require.PanicsWithValue(t, "runtime: missing field directive @guard", func() {
		// Exercise startup validation for an SDL supplied dynamically.
		sdl := "directive @guard on FIELD_DEFINITION type Query { n: Int! @guard }"
		runtime.MustNewExecutableSchema(sdl,
			runtime.Query("n", func(context.Context, struct{}) (int, error) { return 1, nil }))
	})
	require.PanicsWithValue(t, "runtime: Author must implement Node", func() {
		runtime.MustNewExecutableSchema(
			abstract.SDL,
			runtime.Interface[model.Node]("Node"),
			runtime.Object[model.Book]("Book"),
		)
	})
	require.PanicsWithValue(t, "runtime: invalid scalar String", func() {
		runtime.MustNewExecutableSchema(abstract.SDL, runtime.Scalar[model.Code]("String"))
	})
}
