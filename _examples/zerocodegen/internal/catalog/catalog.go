// Package catalog binds the book search schema to its models and resolver.
package catalog

import (
	"context"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

type (
	Book   struct{ ID, Title string }
	Filter struct {
		Prefix string
		Limit  int
	}
)
type SearchArgs struct{ Filter Filter }

// NewSchema validates the supplied SDL and links the resolvers once at startup.
func NewSchema(sdl string) graphql.ExecutableSchema {
	books := []*Book{
		{"1", "Go in Action"},
		{"2", "GraphQL in Action"},
		{"3", "The Go Programming Language"},
	}
	return runtime.MustNewExecutableSchema(sdl,
		runtime.Object[Book]("Book"),
		runtime.Input[Filter]("Filter"),
		runtime.Query("books", func(_ context.Context, a SearchArgs) ([]*Book, error) {
			var matches []*Book
			for _, book := range books {
				if len(matches) >= a.Filter.Limit {
					break
				}
				if strings.HasPrefix(book.Title, a.Filter.Prefix) {
					matches = append(matches, book)
				}
			}
			return matches, nil
		}))
}
