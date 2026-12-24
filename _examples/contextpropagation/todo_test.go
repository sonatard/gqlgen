package contextpropagation

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/client"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/transport"
)

func TestTodo(t *testing.T) {
	for name, schema := range map[string]graphql.ExecutableSchema{"generated": NewExecutableSchema(New()), "runtime": NewRuntimeSchema()} {
		t.Run(name, func(t *testing.T) {
			srv := handler.New(schema)
			srv.AddTransport(transport.POST{})
			srv.Use(extension.Introspection{})
			c := client.New(srv)

			var resp struct {
				TestTodo struct {
					Text    string
					Context struct {
						Value *string
					}
				}
			}
			c.MustPost(`{ testTodo { text context { value } } }`, &resp)

			require.Equal(t, "Test", resp.TestTodo.Text)
			require.NotNil(t, resp.TestTodo.Context.Value)
			require.Equal(t, "Some value", *resp.TestTodo.Context.Value)
		})
	}
}
