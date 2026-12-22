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
