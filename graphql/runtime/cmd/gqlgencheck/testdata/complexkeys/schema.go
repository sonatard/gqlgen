package complexkeys

import (
	"context"

	"github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/complexkeys/catalog"
)

const Schema = `type Query {count:Int!}
type Shop {id:ID!}
type Product @key(fields:"shop {id} code") @key(fields:"sku") @key(fields:"code",resolvable:false) {
 shop: Shop! code: String! sku: Int!
}`

func Valid() {
	runtime.MustNewFederatedSchema(Schema, catalog.Bindings()...)
}
func count(context.Context) (int, error) { return 1, nil }
func Duplicate() {
	runtime.MustNewFederatedSchema(Schema, runtime.Query("count", runtime.NoArgs(count)), runtime.EntityKeys("Product", runtime.Key("sku", catalog.Lookup[catalog.SKU]), runtime.Key("sku", catalog.Lookup[catalog.SKU])))
}
func Missing() {
	runtime.MustNewFederatedSchema(Schema, runtime.Query("count", runtime.NoArgs(count)), runtime.EntityKeys("Product", runtime.Key("sku", catalog.Lookup[catalog.SKU])))
}
func WrongLeaf() {
	runtime.MustNewFederatedSchema(Schema, runtime.Query("count", runtime.NoArgs(count)), runtime.EntityKeys("Product", runtime.Key("sku", catalog.Lookup[catalog.SKU]), runtime.Key("shop{id} code", catalog.Lookup[struct {
		ShopID int
		Code   string
	}])))
}
func WrongPath() {
	runtime.MustNewFederatedSchema(Schema, runtime.Query("count", runtime.NoArgs(count)), runtime.EntityKeys("Product", runtime.Key("sku", catalog.Lookup[catalog.SKU]), runtime.Key("shop{absent} code", catalog.Lookup[catalog.Compound])))
}
func NilLookup() {
	runtime.MustNewFederatedSchema(Schema, runtime.Query("count", runtime.NoArgs(count)), runtime.EntityKeys("Product", runtime.Key[catalog.SKU, catalog.Product]("sku", nil), runtime.Key("shop{id} code", catalog.Lookup[catalog.Compound])))
}

const batchSDL = `type Query{count:Int!} type User @key(fields:"id"){id:ID! name:String!}`

type user struct{ ID, Name string }

func batch[A any](context.Context, []*A) ([]*user, error) { return nil, nil }
func ValidBatch() {
	runtime.MustNewFederatedSchema(batchSDL, runtime.Query("count", runtime.NoArgs(count)), runtime.EntityBatch("User", batch[user]))
}
func MissingBatchKey() {
	runtime.MustNewFederatedSchema(batchSDL, runtime.Query("count", runtime.NoArgs(count)), runtime.EntityBatch("User", batch[struct{ Name string }]))
}
func PrivateKey() {
	runtime.MustNewFederatedSchema(batchSDL, runtime.Query("count", runtime.NoArgs(count)), runtime.EntityBatch("User", batch[struct{ id string }]))
}
func WrongBatchType() {
	runtime.MustNewFederatedSchema(batchSDL, runtime.Query("count", runtime.NoArgs(count)), runtime.EntityBatch("User", batch[struct{ ID int }]))
}

type node interface{ Node() }

func InvalidInterface() {
	runtime.MustNewFederatedSchema(`type Query{count:Int!} interface Node @key(fields:"id"){id:String!} type Item implements Node @key(fields:"id"){id:String!}`,
		runtime.Query("count", runtime.NoArgs(count)), runtime.InterfaceEntity("Node", func(context.Context, string) (node, error) { return nil, nil }))
}
func InvalidRequirement() {
	runtime.MustNewFederatedSchema(`type Query{count:Int!} type User @key(fields:"id"){id:ID! name:String! @requires(fields:"id")}`, runtime.Query("count", runtime.NoArgs(count)), runtime.Entity("User", func(context.Context, string) (*user, error) { return nil, nil }))
}
