package runtime_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime"
)

type (
	guarded     interface{ item() }
	guardedItem struct{ Name string }
)

func (*guardedItem) item() {}

func TestTypeDirectiveGuards(t *testing.T) {
	for _, where := range []string{"Query", "Item", "Node"} {
		t.Run(where, func(t *testing.T) {
			guard := func(name string) string {
				if name == where {
					return " @guard(level: 7)"
				}
				return ""
			}
			sdl := "directive @guard(level:Int!) on OBJECT | INTERFACE | FIELD_DEFINITION\n" +
				"interface Node" + guard("Node") + " {name:String!}\n" +
				"type Item implements Node" + guard("Item") + " {name:String!}\n" +
				"type Query" + guard("Query") + " {item:Item node:Node}"
			calls, checks := 0, 0
			allow := false
			es := runtime.MustNewExecutableSchema(
				sdl,
				runtime.Interface[guarded]("Node"),
				runtime.Object[guardedItem]("Item"),
				runtime.Directive(
					"guard",
					func(ctx context.Context, _ any, next graphql.Resolver, a struct{ Level int }) (any, error) {
						checks++
						if !allow || a.Level != 7 {
							return nil, errors.New("denied")
						}
						return next(ctx)
					},
				),
				runtime.Query("item", runtime.NoArgs(func(context.Context) (*guardedItem, error) {
					calls++
					return &guardedItem{"ok"}, nil
				})),
				runtime.Query("node", runtime.NoArgs(func(context.Context) (guarded, error) {
					calls++
					return &guardedItem{"ok"}, nil
				})),
			)
			q := "{result:item{name}}"
			if where == "Node" {
				q = "{result:node{name}}"
			}
			e := executor.New(es)
			denied := request(t, e, q)
			require.Len(t, denied.Errors, 1)
			require.Equal(t, "denied", denied.Errors[0].Message)
			require.Zero(t, calls)
			allow = true
			got := request(t, e, q)
			require.Empty(t, got.Errors)
			require.JSONEq(t, `{"result":{"name":"ok"}}`, string(got.Data))
			require.Equal(t, 1, calls)
			require.Equal(t, 2, checks)
		})
	}
}

func TestInt64Binding(t *testing.T) {
	const sdl = `directive @limit(max:Int!) on FIELD_DEFINITION
 input Options {count:Int!}
 type Query { echo(n:Int, options:Options!, ids:[Int!]!):[Int!]! @limit(max:4) }`
	type options struct{ Count int64 }
	type args struct {
		N       *int64
		Options options
		IDs     []int64
	}
	es := runtime.MustNewExecutableSchema(
		sdl,
		runtime.Input[options]("Options"),
		runtime.ScalarFunc("Int", graphql.MarshalInt64, graphql.UnmarshalInt64),
		runtime.Directive(
			"limit",
			func(ctx context.Context, _ any, next graphql.Resolver, a struct{ Max int64 }) (any, error) {
				if a.Max != 4 {
					return nil, errors.New("wrong limit")
				}
				return next(ctx)
			},
		),
		runtime.Query(
			"echo",
			func(_ context.Context, a args) ([]int64, error) { return append(a.IDs, *a.N, a.Options.Count), nil },
		),
	)
	got := request(t, executor.New(es), "{echo(n:1,options:{count:2},ids:[3,4])}")
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"echo":[3,4,1,2]}`, string(got.Data))
}

func TestNonNullTimeErrorPresenter(t *testing.T) {
	type entry struct{ CreatedAt time.Time }
	es := runtime.MustNewExecutableSchema(
		"scalar DateTime type Entry {createdAt:DateTime!} type Query {entries:[Entry!]!}",
		runtime.ScalarFunc("DateTime", graphql.MarshalTime, graphql.UnmarshalTime),
		runtime.Object[entry]("Entry"),
		runtime.Query(
			"entries",
			runtime.NoArgs(func(context.Context) ([]*entry, error) { return []*entry{{}}, nil }),
		),
	)
	const legacy = "the requested element is null which the schema does not allow"
	e := executor.New(es)
	e.SetErrorPresenter(func(ctx context.Context, err error) *gqlerror.Error {
		out := graphql.DefaultErrorPresenter(ctx, err)
		if errors.Is(err, graphql.ErrInvalidNull) {
			out.Message = legacy
		}
		return out
	})
	got := request(t, e, "{entries{createdAt}}")
	require.Len(t, got.Errors, 1)
	require.Equal(t, legacy, got.Errors[0].Message)
	require.Equal(t, "entries[0].createdAt", got.Errors[0].Path.String())
}

func TestInt64FieldBinding(t *testing.T) {
	type item struct{}
	es := runtime.MustNewExecutableSchema(
		"type Item { double(n:Int!):Int! } type Query { item:Item! }",
		runtime.Object[item]("Item"),
		runtime.Field(
			"Item",
			"double",
			func(_ context.Context, _ *item, n int64) (int64, error) { return 2 * n, nil },
		),
		runtime.ScalarFunc("Int", graphql.MarshalInt64, graphql.UnmarshalInt64),
		runtime.Query(
			"item",
			runtime.NoArgs(func(context.Context) (*item, error) { return &item{}, nil }),
		),
	)
	got := request(t, executor.New(es), "{item{double(n:3)}}")
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"item":{"double":6}}`, string(got.Data))
}

func TestNestedInt64Binding(t *testing.T) {
	type args struct{ Rows [][]*int64 }
	es := runtime.MustNewExecutableSchema(
		"type Query { echo(rows:[[Int]!]!):[[Int]!]! }",
		runtime.ScalarFunc("Int", graphql.MarshalInt64, graphql.UnmarshalInt64),
		runtime.Query(
			"echo",
			func(_ context.Context, a args) ([][]*int64, error) { return a.Rows, nil },
		),
	)
	got := request(t, executor.New(es), "{echo(rows:[[1,null],[]])}")
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"echo":[[1,null],[]]}`, string(got.Data))
}
