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
