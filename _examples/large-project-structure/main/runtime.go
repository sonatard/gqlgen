package main

import (
	"context"
	_ "embed"

	"github.com/99designs/gqlgen/_examples/large-project-structure/integration"
	"github.com/99designs/gqlgen/_examples/large-project-structure/main/graph"
	"github.com/99designs/gqlgen/_examples/large-project-structure/main/graph/model"
	"github.com/99designs/gqlgen/_examples/large-project-structure/shared"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

//go:embed graph/schema.graphqls
var localSDL string

func newRuntimeSchema(r *graph.Resolver) graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(shared.SDL+"\n"+localSDL+"\n"+integration.SDL,
		runtime.Objects[struct {
			Todo            *model.Todo
			User            *model.User
			Test            *model.Test
			Indicator       *model.Indicator
			CustomZeekIntel *model.CustomZeekIntel
		}](),
		runtime.Inputs[struct {
			NewTodo        *model.NewTodo
			CustomInput    *model.CustomInput
			IndicatorInput *model.IndicatorInput
		}](),
		runtime.Interface[model.ZeekIntel]("ZeekIntel"),
		runtime.InputField("CustomInput", "limit", setLimit),
		runtime.Query("todos", runtime.NoArgs(r.Query().Todos)),
		runtime.Query("tezz", runtime.NoArgs(r.Tezz)),
		runtime.Query("getYaSome", func(ctx context.Context, a struct{ Input *model.CustomInput }) ([]*model.CustomZeekIntel, error) {
			return r.GetYaSome(ctx, a.Input)
		}),
		runtime.Mutation("createTodo", func(ctx context.Context, a struct{ Input model.NewTodo }) (*model.Todo, error) {
			return r.Mutation().CreateTodo(ctx, a.Input)
		}),
		runtime.Mutation("addIndicator", func(ctx context.Context, a struct{ Input model.IndicatorInput }) (*model.Indicator, error) {
			return r.AddIndicator(ctx, a.Input)
		}),
	)
}

func setLimit(_ context.Context, dst *model.CustomInput, v *int) error {
	if v == nil {
		dst.Limit = nil
		return nil
	}
	n, err := graphql.UnmarshalInt32(*v)
	if err != nil {
		return err
	}
	dst.Limit = &n
	return nil
}
