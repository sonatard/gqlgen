package subgraphchecks

import (
	"context"

	"github.com/99designs/gqlgen/graphql/runtime"
)

const ValidSDL = `extend schema @link(url:"https://specs.apollo.dev/federation/v2.3",import:[{name:"@key",as:"@identity"}])
 type Query { count:Int! } type Product @identity(fields:"id") {id:ID!}`

type product struct{ ID string }

func find(context.Context, string) (*product, error) { return nil, nil }
func count(context.Context, struct{}) (int, error)   { return 0, nil }
func Valid() {
	runtime.MustNewFederatedSchemaFor[any](ValidSDL, runtime.Query("count", count), runtime.Entity("Product", find))
}
func ReferenceOnly() {
	runtime.MustNewFederatedSchema(`type Query {count:Int!} type Product @key(fields:"id",resolvable:false){id:ID!}`, runtime.Query("count", count), runtime.Entity("Product", find))
}
func WrongKey() {
	runtime.MustNewFederatedSchema(`type Query {count:Int!} type Product @key(fields:"id"){id:Int!}`, runtime.Query("count", count), runtime.Entity("Product", find))
}
func MissingRoot() {
	runtime.MustNewFederatedSchema(ValidSDL, runtime.Entity("Product", find))
}
