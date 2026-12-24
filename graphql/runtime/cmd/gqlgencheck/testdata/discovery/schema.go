package discovery

import (
	"context"

	"github.com/99designs/gqlgen/graphql/runtime"
)

type (
	root struct{}
	item struct{ ID string }
)

func (root) Query() root                         { return root{} }
func (root) Item(context.Context) (*item, error) { return &item{}, nil }

func GeneratedHints() []runtime.Binding {
	return []runtime.Binding{
		runtime.Stream[*item]("updates"),
		runtime.MethodOrder("Item", "summary", "suffix", "prefix"),
	}
}

func Schema() {
	runtime.MustNewExecutableSchema(`directive @goField(type:String) on FIELD_DEFINITION
type Query{item:Item!} type Item{id:ID! @goField(type:"other.ID")}`, runtime.Resolvers(root{}), runtime.Directives(struct{}{}))
}
