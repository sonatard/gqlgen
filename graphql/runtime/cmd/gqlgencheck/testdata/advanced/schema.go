package advanced

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

type Item struct{}
type Args struct{ Count int }

func resolve(context.Context, *Item, Args) (string, error)                    { return "", nil }
func batch(context.Context, []*Item, int) ([]string, error)                   { return nil, nil }
func optional(*Item) (string, bool)                                           { return "", false }
func directive(context.Context, any, graphql.Resolver, struct{}) (any, error) { return nil, nil }

func init() {
	runtime.MustNewExecutableSchema(`directive @log on FIELD | QUERY
directive @missing on FIELD_DEFINITION
type Query { item: Item @missing }
type Item { a(count:Int!):String! b(count:Int!):String! c(count:Int!):String! d:String }`,
		runtime.Query("item", func(context.Context, struct{}) (*Item, error) { return nil, nil }),
		runtime.Object[Item]("Item"),
		runtime.Resolver("Item", "a", resolve),
		runtime.ModelMethod("Item", "b", false, resolve),
		runtime.BatchArg("Item", "c", batch),
		runtime.OptionalString("Item", "d", optional),
		runtime.ExecutableDirective("log", directive),
		runtime.MissingDirective("missing"))
	runtime.MustNewExecutableSchema(`directive @log on FIELD_DEFINITION
type Query { item: Item }
type Item { a(count:String!):String! b(count:Int!):Int! c(count:Boolean!):String! d:String! }`,
		runtime.Query("item", func(context.Context, struct{}) (*Item, error) { return nil, nil }),
		runtime.Object[Item]("Item"),
		runtime.Resolver("Item", "a", resolve),
		runtime.ModelMethod("Item", "b", true, resolve),
		runtime.BatchArg("Item", "c", batch),
		runtime.OptionalString("Item", "d", optional),
		runtime.ExecutableDirective("log", directive),
		runtime.MissingDirective("unknown"))
}
