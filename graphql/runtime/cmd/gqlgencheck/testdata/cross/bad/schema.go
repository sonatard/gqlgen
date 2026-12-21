package bad

import (
	"github.com/99designs/gqlgen/graphql"
	rt "github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/cross/catalog"
)

const SDL = "type Query { books(filter: Filter!): [Book!]! } input Filter { limit: Int! } type Book { title: Int! }"

func New() graphql.ExecutableSchema {
	groups := append(catalog.Models(), catalog.Queries()...)
	return rt.MustNewExecutableSchema(SDL, groups...)
}
