// Run with go run ./zerocodegen from the _examples module.
package main

import (
	_ "embed"
	"flag"
	"log"
	"net/http"
	"os"

	"github.com/99designs/gqlgen/_examples/zerocodegen/internal/catalog"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
)

//go:embed schema.graphql
var embeddedSchema string

func server(path string) (http.Handler, error) {
	sdl := embeddedSchema
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		sdl = string(data)
	}
	h := handler.New(catalog.NewSchema(sdl))
	h.AddTransport(transport.POST{})
	return h, nil
}

func main() {
	schema := flag.String(
		"schema",
		"",
		"read SDL from this file at startup instead of using the embedded schema",
	)
	flag.Parse()
	h, err := server(*schema)
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", h))
}
