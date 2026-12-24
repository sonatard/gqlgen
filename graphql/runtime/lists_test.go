package runtime_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/graphql/runtime/internal/lists"
	"github.com/99designs/gqlgen/graphql/runtime/internal/model"
)

type listRoot struct{}

func (listRoot) Query() lists.QueryResolver { return listRoot{} }
func (listRoot) Values(_ context.Context, items []*string, prefix string) ([]*string, error) {
	for i, v := range items {
		if v != nil {
			items[i] = new(prefix + *v)
		}
	}
	return items, nil
}
func (listRoot) Matrix(_ context.Context, rows [][]*int) ([][]*int, error) { return rows, nil }

func (r listRoot) Grid(ctx context.Context, rows [][]*model.Filter) ([][]string, error) {
	out := make([][]string, len(rows))
	for i, row := range rows {
		labels, err := r.Labels(ctx, row)
		if err != nil {
			return nil, err
		}
		out[i] = labels
	}
	return out, nil
}

func (listRoot) Total(_ context.Context, numbers []int) (int, error) {
	sum := 0
	for _, n := range numbers {
		sum += n
	}
	return sum, nil
}

func (listRoot) Labels(_ context.Context, filters []*model.Filter) ([]string, error) {
	out := make([]string, len(filters))
	for i, f := range filters {
		out[i] = fmt.Sprintf("%s:%d", f.Prefix, f.Limit)
	}
	return out, nil
}

func (r listRoot) Echo(ctx context.Context, options model.Options) ([]string, error) {
	labels, err := r.Labels(ctx, options.Filters)
	return append(options.Tags, labels...), err
}

func trim(ctx context.Context, _ any, next graphql.Resolver) (any, error) {
	v, err := next(ctx)
	if err != nil {
		return nil, err
	}
	return strings.TrimSpace(v.(string)), nil
}

func maxSize(ctx context.Context, _ any, next graphql.Resolver, size int) (any, error) {
	v, err := next(ctx)
	if err == nil && len(v.([]int)) > size {
		return nil, fmt.Errorf("maximum length is %d", size)
	}
	return v, err
}

func validate(ctx context.Context, _ any, next graphql.Resolver) (any, error) {
	v, err := next(ctx)
	if err == nil && len(v.(model.Options).Tags) == 0 {
		return nil, errors.New("empty tags")
	}
	return v, err
}

func listModes() map[string]*executor.Executor {
	return map[string]*executor.Executor{
		"table":   newListExecutor("table"),
		"runtime": newListExecutor("runtime"),
	}
}

func newListExecutor(mode string) *executor.Executor {
	r := listRoot{}
	if mode == "table" {
		return executor.New(
			lists.NewExecutableSchema(
				lists.Config{
					Resolvers:  r,
					Directives: lists.DirectiveRoot{Trim: trim, Max: maxSize, Validate: validate},
				},
			),
		)
	}
	e := runtime.MustNewExecutableSchema(
		lists.SDL,
		runtime.Input[model.Options]("Options"),
		runtime.Input[model.Filter]("Filter"),
		runtime.Query(
			"matrix",
			func(ctx context.Context, a struct{ Rows [][]*int }) ([][]*int, error) { return r.Matrix(ctx, a.Rows) },
		),
		runtime.Query(
			"grid",
			func(ctx context.Context, a struct{ Rows [][]*model.Filter }) ([][]string, error) {
				return r.Grid(ctx, a.Rows)
			},
		),
		runtime.Query("values", func(ctx context.Context, a struct {
			Items  []*string
			Prefix string
		},
		) ([]*string, error) {
			return r.Values(ctx, a.Items, a.Prefix)
		}),
		runtime.Query(
			"total",
			func(ctx context.Context, a struct{ Numbers []int }) (int, error) { return r.Total(ctx, a.Numbers) },
		),
		runtime.Query(
			"labels",
			func(ctx context.Context, a struct{ Filters []*model.Filter }) ([]string, error) {
				return r.Labels(ctx, a.Filters)
			},
		),
		runtime.Query(
			"echo",
			func(ctx context.Context, a struct{ Options model.Options }) ([]string, error) {
				return r.Echo(ctx, a.Options)
			},
		),
		runtime.Directive(
			"validate",
			func(ctx context.Context, obj any, next graphql.Resolver, _ struct{}) (any, error) {
				return validate(ctx, obj, next)
			},
		),
		runtime.Directive(
			"trim",
			func(ctx context.Context, obj any, next graphql.Resolver, _ struct{}) (any, error) {
				return trim(ctx, obj, next)
			},
		),
		runtime.Directive(
			"max",
			func(ctx context.Context, obj any, next graphql.Resolver, a struct{ Size int }) (any, error) {
				return maxSize(ctx, obj, next, a.Size)
			},
		),
	)
	return executor.New(e)
}

func TestLists(t *testing.T) {
	m := listModes()
	for _, tc := range []struct{ query, data string }{
		{`{matrix a:matrix(rows:[]) b:matrix(rows:[null,[],[1,null,3]])}`, `{"matrix":null,"a":[],"b":[null,[],[1,null,3]]}`},
		{`{matrix(rows:7) grid(rows:[[{prefix:" A "}],[],[{prefix:"B",limit:3}]])}`, `{"matrix":[[7]],"grid":[["A:10"],[],["B:3"]]}`},
		{`{values a:values(items:null) b:values(items:[])}`, `{"values":null,"a":null,"b":[]}`},
		{`{values(items:["a",null,"b"],prefix:" x ")}`, `{"values":["xa",null,"xb"]}`},
		{`{total(numbers:5) labels(filters:{prefix:" A "})}`, `{"total":5,"labels":["A:10"]}`},
		{`{echo(options:{tags:["tag"],filters:[{prefix:" A "},{prefix:"B",limit:2}]})}`, `{"echo":["tag","A:10","B:2"]}`},
	} {
		want, got := request(t, m["table"], tc.query), request(t, m["runtime"], tc.query)
		require.Empty(t, want.Errors)
		require.Empty(t, got.Errors)
		require.Equal(t, string(want.Data), string(got.Data))
		require.JSONEq(t, tc.data, string(got.Data))
	}
}

func totalRequest(t testing.TB, e *executor.Executor, values []any) *graphql.Response {
	ctx := graphql.StartOperationTrace(context.Background())
	op, errs := e.CreateOperationContext(ctx, &graphql.RawParams{
		Query:     `query($numbers:[Int!]!){total(numbers:$numbers)}`,
		Variables: map[string]any{"numbers": values},
	})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	h, ctx := e.DispatchOperation(ctx, op)
	return h(ctx)
}

func numbers(n int) []any {
	v := make([]any, n)
	for i := range v {
		v[i] = 1
	}
	return v
}

func TestListDirective(t *testing.T) {
	m := listModes()
	for _, n := range []int{0, 1000, 1001} {
		want := totalRequest(t, m["table"], numbers(n))
		got := totalRequest(t, m["runtime"], numbers(n))
		require.Equal(t, want.Errors.Error(), got.Errors.Error())
		require.Equal(t, string(want.Data), string(got.Data))
		if n > 1000 {
			require.Contains(t, got.Errors.Error(), "maximum length is 1000")
		} else {
			require.JSONEq(t, fmt.Sprintf(`{"total":%d}`, n), string(got.Data))
		}
	}
}

func BenchmarkListArguments(b *testing.B) {
	m := listModes()
	for _, n := range []int{1, 100, 1000} {
		v := numbers(n)
		for _, mode := range []string{"table", "runtime"} {
			b.Run(fmt.Sprintf("%d/mode=%s", n, mode), func(b *testing.B) {
				e := m[mode]
				b.ReportAllocs()
				for b.Loop() {
					if resp := totalRequest(b, e, v); len(resp.Errors) > 0 {
						b.Fatal(resp.Errors)
					}
				}
			})
		}
	}
}

func TestInputObjectDirective(t *testing.T) {
	m := listModes()
	q := `{ echo(options:{tags:[],filters:[]}) }`
	want, got := request(t, m["table"], q), request(t, m["runtime"], q)
	require.Contains(t, got.Errors.Error(), "empty tags")
	require.Equal(t, want.Errors.Error(), got.Errors.Error())
	require.Equal(t, string(want.Data), string(got.Data))
}

func TestBadListBindings(t *testing.T) {
	// A dynamically supplied schema still needs startup validation.
	sdl := "type Query { names(items:[String]): [String!]! }"
	require.PanicsWithValue(t, "runtime: invalid argument names.items", func() {
		runtime.MustNewExecutableSchema(
			sdl,
			runtime.Query(
				"names",
				func(context.Context, struct{ Items []string }) ([]string, error) { return nil, nil },
			),
		)
	})
	require.PanicsWithValue(t, "runtime: missing input directive @trim", func() {
		runtime.MustNewExecutableSchema(lists.SDL, runtime.Input[model.Filter]("Filter"))
	})
}

func TestNestedListInputField(t *testing.T) {
	type box struct{ Rows [][][]*int }
	es := runtime.MustNewExecutableSchema(
		"input Box { rows: [[[Int]]] } type Query { echo(box: Box!): [[[Int]]] }",
		runtime.Input[box]("Box"),
		runtime.Query(
			"echo",
			func(_ context.Context, a struct{ Box box }) ([][][]*int, error) { return a.Box.Rows, nil },
		),
	)
	resp := request(t, executor.New(es), `{echo(box:{rows:[null,[],[[1,null],[],null]]})}`)
	require.Empty(t, resp.Errors)
	require.JSONEq(t, `{"echo":[null,[],[[1,null],[],null]]}`, string(resp.Data))
}

func BenchmarkNestedLists(b *testing.B) {
	modes := listModes()
	for _, mode := range []string{"table", "runtime"} {
		b.Run("link/mode="+mode, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = newListExecutor(mode)
			}
		})
		for _, n := range []int{1, 32} {
			rows := make([]any, n)
			for i := range rows {
				rows[i] = numbers(16)
			}
			params := graphql.RawParams{
				Query:     `query($r:[[Int]]){matrix(rows:$r)}`,
				Variables: map[string]any{"r": rows},
			}
			b.Run(fmt.Sprintf("rows%d/mode=%s", n, mode), func(b *testing.B) {
				e := modes[mode]
				b.ReportAllocs()
				for b.Loop() {
					ctx := graphql.StartOperationTrace(context.Background())
					op, errs := e.CreateOperationContext(ctx, &params)
					if len(errs) > 0 {
						b.Fatal(errs)
					}
					h, ctx := e.DispatchOperation(ctx, op)
					if resp := h(ctx); len(resp.Errors) > 0 {
						b.Fatal(resp.Errors)
					}
				}
			})
		}
	}
}
