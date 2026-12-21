package external

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	rt "github.com/99designs/gqlgen/graphql/runtime"
)

type Book struct{ Title string }
type Filter struct{ Limit int }
type Args struct{ Filter Filter }

func books(context.Context, Args) ([]*Book, error) { panic("analysis must not call the resolver") }

func NewSchema(sdl string) graphql.ExecutableSchema {
	return rt.MustNewExecutableSchema(sdl,
		rt.Object[Book]("Book"),
		rt.Input[Filter]("Filter"),
		rt.Query("books", books))
}

func Missing(sdl string) graphql.ExecutableSchema {
	return rt.MustNewExecutableSchema(sdl, rt.Query("books", books))
}

func Dynamic(sdl string, bindings ...rt.Binding) graphql.ExecutableSchema {
	return rt.MustNewExecutableSchema(sdl, bindings...)
}
