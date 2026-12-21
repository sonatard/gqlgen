// Run with go run ./zerocodegen from the _examples module.
package main

import (
	"context"
	_ "embed"
	"log"
	"net/http"
	"strings"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/99designs/gqlgen/graphql/runtime"
)

//go:embed schema.graphql
var schema string

type Book struct{ ID, Title string }
type Filter struct {
	Prefix string
	Limit  int
}
type SearchArgs struct{ Filter Filter }

func server() http.Handler {
	books := []*Book{{"1", "Go in Action"}, {"2", "GraphQL in Action"}, {"3", "The Go Programming Language"}}
	es := runtime.MustNewExecutableSchema(schema,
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
	h := handler.New(es)
	h.AddTransport(transport.POST{})
	return h
}

func main() {
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", server()))
}
