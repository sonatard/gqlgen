package selection

import (
	"context"
	_ "embed"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

//go:embed schema.graphql
var schemaSDL string

// NewRuntimeSchema links the same models and resolver as the generated example.
func NewRuntimeSchema() graphql.ExecutableSchema {
	r := &queryResolver{&Resolver{}}
	return runtime.MustNewExecutableSchema(schemaSDL,
		runtime.Interface[Event]("Event"),
		runtime.Object[Post]("Post"),
		runtime.Object[Like]("Like"),
		runtime.ScalarFunc("Time", graphql.MarshalTime, graphql.UnmarshalTime),
		runtime.Query("events", func(ctx context.Context, _ struct{}) ([]Event, error) { return r.Events(ctx) }),
	)
}
