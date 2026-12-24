package listchecks

import (
	"context"

	"github.com/99designs/gqlgen/graphql/runtime"
)

const schema = "type Query { echo(rows: [[[Int]]]): [[[Int]]] }"

type args struct{ Rows [][][]*int }

func Valid() {
	runtime.MustNewExecutableSchema(schema, runtime.Query("echo", func(_ context.Context, a args) ([][][]*int, error) { return a.Rows, nil }))
}

func WrongDepth() {
	runtime.MustNewExecutableSchema(schema, runtime.Query("echo", func(context.Context, struct{ Rows [][]*int }) ([][][]*int, error) { return nil, nil }))
}

func WrongNullability() {
	runtime.MustNewExecutableSchema(schema, runtime.Query("echo", func(context.Context, args) ([][][]int, error) { return nil, nil }))
}

func InvalidSDL() {
	runtime.MustNewExecutableSchema("type Query { echo: [[Int] }")
}
