package runtime_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/batchglobal/model"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/batchglobal/table"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/batchresolvers"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime"
)

func batchModes(t testing.TB) map[string]*executor.Executor {
	sdl, err := os.ReadFile("../../codegen/testserver/tablemode/batchglobal/schema.graphql")
	require.NoError(t, err)
	e := runtime.MustNewExecutableSchema(string(sdl),
		runtime.Object[model.User]("User"),
		runtime.Object[model.Post]("Post"),
		runtime.Object[model.Author]("Author"),
		runtime.Query("users", func(ctx context.Context, _ struct{}) ([]*model.User, error) {
			return batchresolvers.GlobalQuery{}.Users(ctx)
		}),
		runtime.Batch("User", "posts", batchresolvers.GlobalUser{}.Posts),
		runtime.Batch("Post", "author", batchresolvers.GlobalPost{}.Author),
	)
	return map[string]*executor.Executor{
		"table":   executor.New(table.NewSchema()),
		"runtime": executor.New(e),
	}
}

const batchQuery = `{users {id name posts {id title author {id}}}}`

func TestBatch(t *testing.T) {
	m := batchModes(t)
	for _, q := range []string{batchQuery, `{users{a:posts{title} b:posts{author{id}}}}`, query} {
		want, got := request(t, m["table"], q), request(t, m["runtime"], q)
		require.Empty(t, want.Errors)
		require.Empty(t, got.Errors)
		require.Equal(t, string(want.Data), string(got.Data))
	}
}

func BenchmarkBatch(b *testing.B) {
	m := batchModes(b)
	for _, mode := range []string{"table", "runtime"} {
		b.Run("mode="+mode, func(b *testing.B) {
			e := m[mode]
			b.ReportAllocs()
			for b.Loop() {
				if resp := request(b, e, batchQuery); len(resp.Errors) > 0 {
					b.Fatal(resp.Errors)
				}
			}
		})
	}
}

func TestGoFieldBatch(t *testing.T) {
	type item struct{ Name string }
	query := runtime.Query("item", runtime.NoArgs(func(context.Context) (*item, error) {
		return &item{}, nil
	}))
	batch := runtime.Batch("Item", "name", func(context.Context, []*item) ([]string, error) {
		return nil, nil
	})
	resolver := runtime.Resolver(
		"Item",
		"name",
		func(context.Context, *item, struct{}) (string, error) {
			return "", nil
		},
	)
	field := runtime.Field("Item", "name", func(context.Context, *item, int) (string, error) {
		return "", nil
	})
	const missing = "runtime: Item.name requires Batch, BatchArg or BatchQueryReference"
	for _, tc := range []struct {
		field, options string
		binding        runtime.Binding
		want           string
	}{
		{"name", "batch:false", nil, ""},
		{"name", "batch:false forceResolver:true", nil, "runtime: missing resolver Item.name"},
		{"name", "batch:false forceResolver:true", resolver, ""},
		{"name", "batch:true forceResolver:true", batch, ""},
		{"name", "batch:true forceResolver:false", batch, ""},
		{"name", "batch:true forceResolver:true", resolver, missing},
		{"name(n:Int!)", "batch:true", field, missing},
	} {
		t.Run(tc.field+" "+tc.options, func(t *testing.T) {
			sdl := `directive @goField(batch:Boolean forceResolver:Boolean) on FIELD_DEFINITION
type Query {item:Item!} type Item {` + tc.field + `:String! @goField(` + tc.options + `)}`
			bindings := []runtime.Binding{runtime.Object[item]("Item"), query}
			if tc.binding != nil {
				bindings = append(bindings, tc.binding)
			}
			build := func() { runtime.MustNewExecutableSchema(sdl, bindings...) }
			if tc.want != "" {
				require.PanicsWithValue(t, tc.want, build)
			} else {
				require.NotPanics(t, build)
			}
		})
	}
}
