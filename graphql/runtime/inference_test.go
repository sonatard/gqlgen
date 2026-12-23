package runtime

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"
)

func TestExplicitModelsBeforeAndAfterTraversal(t *testing.T) {
	type chosen struct{ ID string }
	type alternate struct{ ID string }
	const sdl = "type Query { item: Item } type Item { id: ID! } input Filter { id: ID! }"
	for _, name := range []string{"Item", "Filter"} {
		t.Run(name, func(t *testing.T) {
			MustNewExecutableSchema(
				sdl,
				Object[chosen]("Item"),
				Input[chosen]("Filter"),
				func(b *builder) {
					d := discovery{
						builder:  b,
						seen:     map[string]reflect.Type{},
						inferred: map[string]reflect.Type{},
					}
					for range 2 {
						d.infer(ast.NamedType(name, nil), reflect.TypeFor[alternate]())
						d.model(b.e.Schema().Types[name], reflect.TypeFor[chosen]())
					}
					require.Empty(t, d.inferred)
					require.Equal(t, reflect.TypeFor[chosen](), b.inputs["Filter"])
					require.IsType(t, (**chosen)(nil), b.objects["Item"])
				},
				Query("item", NoArgs(func(context.Context) (*chosen, error) { return nil, nil })),
			)
		})
	}
}
