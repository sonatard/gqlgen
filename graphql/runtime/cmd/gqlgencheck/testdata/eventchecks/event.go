package eventchecks

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

const marked = "directive @subscriptionContext on FIELD_DEFINITION type Subscription { ticks: Int! @subscriptionContext }"
const plain = "type Subscription { ticks: Int! }"

func MissingMarker() {
	runtime.MustNewExecutableSchema(plain, runtime.EventSubscription("ticks", func(context.Context, struct{}) (<-chan graphql.Event[int], error) { return nil, nil }))
}
func MissingEvent() {
	runtime.MustNewExecutableSchema(marked, runtime.Subscription("ticks", func(context.Context, struct{}) (<-chan int, error) { return nil, nil }))
}
func WrongResult() {
	runtime.MustNewExecutableSchema(marked, runtime.EventSubscription("ticks", func(context.Context, struct{}) (<-chan graphql.Event[string], error) { return nil, nil }))
}

func NilNoArgs() {
	runtime.MustNewExecutableSchema("type Query { greeting: String! }", runtime.Query("greeting", runtime.NoArgs[string](nil)))
}

type item struct{ Value string }

func MissingForcedResolver() {
	runtime.MustNewExecutableSchema(`directive @goField(forceResolver:Boolean) on FIELD_DEFINITION
 type Query {item:Item!} type Item {value:String! @goField(forceResolver:true)}`,
		runtime.Object[item]("Item"), runtime.Query("item", runtime.NoArgs(func(context.Context) (*item, error) { return &item{}, nil })))
}

const batchSDL = `directive @goField(batch:Boolean) on FIELD_DEFINITION
 type Query {item:Item!} type Item {value:String! @goField(batch:true)}`

func WrongBatch() {
	runtime.MustNewExecutableSchema(batchSDL, runtime.Object[item]("Item"), runtime.Query("item", runtime.NoArgs(func(context.Context) (*item, error) { return &item{}, nil })),
		runtime.Computed("Item", "value", func(context.Context, *item) (string, error) { return "", nil }))
}

func DynamicBatch(extra runtime.Binding) {
	runtime.MustNewExecutableSchema(batchSDL, runtime.Object[item]("Item"), runtime.Query("item", runtime.NoArgs(func(context.Context) (*item, error) { return &item{}, nil })), extra)
}
