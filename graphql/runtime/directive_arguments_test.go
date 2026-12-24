package runtime_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime"
)

func TestDirectiveArgumentOrderAndReuse(t *testing.T) {
	type params struct {
		Suffix *string
		Count  int
		Prefix string
	}
	greeting := runtime.NoArgs(func(context.Context) (string, error) { return "ok", nil })
	var seen []params
	e := executor.New(runtime.MustNewExecutableSchema(
		`
 directive @test(prefix:String!,count:Int!,suffix:String) on FIELD_DEFINITION
 type Query {
 first:String! @test(prefix:"a",count:1,suffix:"end")
 second:String! @test(prefix:"b",count:2)
 }`,
		runtime.Query("first", greeting),
		runtime.Query("second", greeting),
		runtime.Directive(
			"test",
			func(ctx context.Context, _ any, next graphql.Resolver, a params) (any, error) {
				seen = append(seen, a)
				return next(ctx)
			},
		),
	))
	for _, q := range []string{"{first}", "{second}"} {
		require.Empty(t, request(t, e, q).Errors)
	}
	end := "end"
	require.Equal(t, []params{{&end, 1, "a"}, {nil, 2, "b"}}, seen)
}
