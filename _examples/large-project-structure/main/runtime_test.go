package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/99designs/gqlgen/_examples/large-project-structure/integration"
	"github.com/99designs/gqlgen/_examples/large-project-structure/main/graph"
	"github.com/99designs/gqlgen/graphql/handler"
)

func TestComposedSchema(t *testing.T) {
	r := &graph.Resolver{ExternalQueryResolver: &integration.Resolver{}}
	generated := handler.NewDefaultServer(graph.NewExecutableSchema(graph.Config{Resolvers: r}))
	linked := handler.NewDefaultServer(newRuntimeSchema(r))
	for _, query := range []string{
		"{ todos { id text } tezz { id } }",
		"{ getYaSome(input:{limit:2}) { ... on ZeekIntel { id name } extraField } }",
		"{ getYaSome { id } }",
		`mutation { addIndicator(input:{indicator:"abc",indicatorType:"type",metaSource:"src"}) { id indicator indicatorType metaSource } }`,
	} {
		t.Run(query, func(t *testing.T) {
			run := func(h http.Handler) any {
				body, err := json.Marshal(map[string]string{"query": query})
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest(http.MethodPost, "/query", bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				var response map[string]any
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response["errors"] != nil || response["data"] == nil {
					t.Fatal(w.Body.String())
				}
				return response["data"]
			}
			if want, got := run(generated), run(linked); !reflect.DeepEqual(want, got) {
				t.Fatalf("generated %v, runtime %v", want, got)
			}
		})
	}
}
