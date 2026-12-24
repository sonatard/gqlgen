package sample

import (
	"context"

	rt "github.com/99designs/gqlgen/graphql/runtime"
)

type user struct{ ID string }
type args struct{ ID string }

func lookup(context.Context, args) (*user, error) { return nil, nil }

const schema = `
schema {query: Root}
type Root { user(id: ID!): User }
type User { id: ID! }
`

func good(dynamic rt.Binding, sdl string) {
	rt.MustNewExecutableSchema(schema, rt.Query("user", lookup), rt.Object[user]("User"))
	rt.MustNewExecutableSchema(schema, dynamic)
	rt.MustNewExecutableSchema(sdl, rt.Query("another", lookup))
	rt.MustNewExecutableSchema("type Query{ names(tags:[String]):[String!]! }", rt.Query("names", func(context.Context, struct{ Tags []*string }) ([]string, error) { return nil, nil }))
	rt.MustNewExecutableSchema("type Query{ ping:Int! } type Subscription{ ticks:Int! }",
		rt.Query("ping", func(context.Context, struct{}) (int, error) { return 1, nil }),
		rt.Subscription("ticks", func(context.Context, struct{}) (<-chan int, error) { return nil, nil }))
}

func bad() {
	rt.MustNewExecutableSchema(schema, rt.Object[user]("User"))
	rt.MustNewExecutableSchema(schema, rt.Query("user", lookup), rt.Query("user", lookup))
	rt.MustNewExecutableSchema(schema, rt.Query("another", lookup), rt.Query("user", lookup))
	rt.MustNewExecutableSchema(schema, rt.Object[user]("User"), rt.Query("user", func(context.Context, struct{ ID int }) (user, error) { return user{}, nil }))
	rt.MustNewExecutableSchema("type Query{count(limit:Int):Int!}", rt.Query("count", func(context.Context, struct{ Limit int }) (int, error) { return 0, nil }))
	rt.MustNewExecutableSchema("type Query{count:Int!}", rt.Query("count", func(context.Context, struct{}) (string, error) { return "", nil }))
	rt.MustNewExecutableSchema("type Query { broken")
}

func generic[T any](fn func(context.Context, struct{}) ([]T, error)) {
	rt.MustNewExecutableSchema("type Query { names:[String!]! }", rt.Query("names", fn))
}
