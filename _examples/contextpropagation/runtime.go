package contextpropagation

import (
	"context"
	_ "embed"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

//go:embed schema.graphql
var schemaSDL string

// NewRuntimeSchema binds the same directive and resolvers from the SDL.
func NewRuntimeSchema() graphql.ExecutableSchema {
	r := new(Resolver)
	return runtime.MustNewExecutableSchema(
		schemaSDL,
		runtime.Object[Todo]("Todo"),
		runtime.Object[TodoContext]("TodoContext"),
		runtime.Query("testTodo", runtime.NoArgs(r.TestTodo)),
		runtime.Computed("TodoContext", "value", r.Value),
		runtime.Directive(
			"withContext",
			func(ctx context.Context, obj any, next graphql.Resolver, a struct{ Value string }) (any, error) {
				return withContext(ctx, obj, next, a.Value)
			},
		),
	)
}
