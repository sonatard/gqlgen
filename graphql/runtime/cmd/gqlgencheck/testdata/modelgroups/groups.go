package modelgroups

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

type user struct {
	Name string
	Tags []string
}
type filter struct{ Name string }
type objects struct{ User *user }
type inputs struct{ Filter *filter }

const schema = `input Filter { name:String! } type User { name:String! tags(limit:Int):[String!]! } type Query { user(filter:Filter!):User! }`

func get(_ context.Context, a struct{ Filter filter }) (*user, error) {
	return &user{a.Filter.Name, []string{"go"}}, nil
}
func Bindings() []runtime.Binding {
	return []runtime.Binding{runtime.Objects[objects]("tags"), runtime.Inputs[inputs](), runtime.Query("user", get)}
}
func Valid() graphql.ExecutableSchema { return runtime.MustNewExecutableSchema(schema, Bindings()...) }
func BadField() {
	runtime.MustNewExecutableSchema(schema, runtime.Objects[struct{ User user }]("tags"))
}
func Duplicate() {
	runtime.MustNewExecutableSchema(schema, runtime.Objects[objects]("tags"), runtime.Object[user]("User"), runtime.Inputs[inputs](), runtime.Query("user", get))
}
