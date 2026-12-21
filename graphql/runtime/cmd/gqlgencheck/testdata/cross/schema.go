package cross

import (
	"context"
	"slices"

	"github.com/99designs/gqlgen/graphql"
	rt "github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/cross/catalog"
)

const SDL = "type Query { featured: Book books(filter: Filter!): [Book!]! } input Filter { limit: Int! } type Book { title: String! }"

func New() graphql.ExecutableSchema {
	groups := slices.Concat(catalog.Models(), catalog.Queries())
	groups = append(groups, []rt.Binding{rt.Query("featured", func(context.Context, struct{}) (*catalog.Book, error) { return nil, nil })}...)
	return rt.MustNewExecutableSchema(SDL, groups...)
}

func Dynamic(sdl string, d catalog.Dynamic) graphql.ExecutableSchema {
	return rt.MustNewExecutableSchema(sdl, append(d.Models(), catalog.Queries()...)...)
}
