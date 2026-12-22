package main

import (
	"log"
	"net/http"
	"os"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/_examples/large-project-structure/integration"
	"github.com/99designs/gqlgen/_examples/large-project-structure/main/graph"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/lru"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/99designs/gqlgen/graphql/playground"
)

const defaultPort = "8080"

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}

	// Create a new executable schema with the composed resolver
	r := &graph.Resolver{ExternalQueryResolver: &integration.Resolver{}}
	var schema graphql.ExecutableSchema
	if os.Getenv("GQLGEN_RUNTIME") == "1" {
		schema = newRuntimeSchema(r)
	} else {
		schema = graph.NewExecutableSchema(graph.Config{Resolvers: r})
	}
	srv := handler.NewDefaultServer(schema)

	srv.AddTransport(transport.Options{})
	srv.AddTransport(transport.GET{})
	srv.AddTransport(transport.POST{})

	srv.SetQueryCache(lru.New[*ast.QueryDocument](1000))

	srv.Use(extension.Introspection{})
	srv.Use(extension.AutomaticPersistedQuery{
		Cache: lru.New[string](100),
	})

	http.Handle("/", playground.Handler("GraphQL playground", "/query"))
	http.Handle("/query", srv)

	log.Printf("connect to http://localhost:%s/ for GraphQL playground", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
