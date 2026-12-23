package rootdirs

import "github.com/99designs/gqlgen/graphql/runtime"

type root struct{}

func Schema() {
	runtime.MustNewExecutableSchema(`directive @auth(v:String) on OBJECT | FIELD_DEFINITION
directive @meta on OBJECT
directive @goModel on OBJECT
type Query @auth(v:null) @meta @goModel { item:String @auth }
type Mutation @auth { set:String }
type Subscription @auth { event:String }`, runtime.Resolvers(root{}), runtime.SkipDirective("meta"))
}
