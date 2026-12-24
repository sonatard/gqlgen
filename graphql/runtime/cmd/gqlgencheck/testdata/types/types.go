package fixtures

import (
	"context"
	"io"

	"github.com/99designs/gqlgen/graphql"
	rt "github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/plugin/federation/fedruntime"
)

const schema = `
directive @validate(limit:Int!, tags:[String!]) on INPUT_OBJECT | INPUT_FIELD_DEFINITION | ARGUMENT_DEFINITION | FIELD_DEFINITION
directive @unused on FIELD_DEFINITION
scalar Code
interface Node { id: ID! }
type Book implements Node { id: ID! }
type Author implements Node { id: ID! }
union Result = Book | Author
input Filter @validate(limit:3){ title:String @validate(limit:2) }
type Query { search(filter:Filter! @validate(limit:1)): [Result!]! @validate(limit:4) }
`

type node interface{ IsNode() }
type book struct{ ID string }

func (*book) IsNode() {}

type author struct{ ID string }

func (author) IsNode() {}

type invalid struct{ ID string }
type filter struct{ Title *string }
type code string

func (code) MarshalGQL(io.Writer)    {}
func (*code) UnmarshalGQL(any) error { return nil }

type invalidCode string

func (invalidCode) MarshalGQL(io.Writer) {}

type args struct{ Filter filter }

func search(context.Context, args) ([]node, error) { return nil, nil }
func validate(ctx context.Context, obj any, next graphql.Resolver, a struct {
	Tags  []string
	Limit int
}) (any, error) {
	return next(ctx)
}
func wrong(ctx context.Context, obj any, next graphql.Resolver, a struct {
	Limit *int
	Tags  []*string
}) (any, error) {
	return next(ctx)
}

func good(dynamic rt.Binding) {
	rt.MustNewExecutableSchema(schema,
		rt.Directive("validate", validate),
		rt.Query("search", search),
		rt.Interface[node]("Node"), rt.Union[node]("Result"),
		rt.Object[author]("Author"), rt.Object[book]("Book"),
		rt.Input[filter]("Filter"), rt.Scalar[code]("Code"))
	rt.MustNewExecutableSchema(schema, rt.Interface[node]("Node"), dynamic)
}

func bad() {
	rt.MustNewExecutableSchema(schema,
		rt.Interface[node]("Node"), rt.Union[node]("Result"),
		rt.Object[invalid]("Author"), rt.Input[filter]("Filter"), rt.Query("search", search),
		rt.Scalar[invalidCode]("Code"), rt.Directive("validate", wrong),
		rt.Directive("validate", validate), rt.Directive("absent", validate))
	rt.MustNewExecutableSchema(schema, rt.Object[book]("Book"), rt.Object[book]("Author"),
		rt.Input[filter]("Filter"), rt.Union[node]("Result"), rt.Query("search", search))
	rt.MustNewExecutableSchema("directive @deny on FIELD type Query{n:Int!}", rt.Directive("deny", func(context.Context, any, graphql.Resolver, struct{}) (any, error) { return nil, nil }), rt.Query("n", func(context.Context, struct{}) (int, error) { return 0, nil }))
}

const fieldsSDL = `
type Query { count:Int! }
type Book { id:ID!, label(prefix:String!):String!, title:String!, names:[String!]! }
`

func count(context.Context, struct{}) (int, error) { return 0, nil }

func fields() {
	rt.MustNewExecutableSchema(fieldsSDL, rt.Query("count", count), rt.Object[book]("Book"),
		rt.Field("Book", "label", func(context.Context, *book, string) (string, error) { return "", nil }),
		rt.Computed("Book", "title", func(context.Context, *book) (string, error) { return "", nil }),
		rt.Batch("Book", "names", func(context.Context, []*book) ([][]string, error) { return nil, nil }))
	rt.MustNewExecutableSchema(fieldsSDL, rt.Query("count", count), rt.Object[book]("Book"),
		rt.Field("Book", "label", func(context.Context, *author, int) (string, error) { return "", nil }),
		rt.Computed("Book", "title", func(context.Context, *book) (*string, error) { return nil, nil }),
		rt.Batch("Book", "names", func(context.Context, []*book) ([]string, error) { return nil, nil }))
}

func missing() {
	rt.MustNewExecutableSchema("directive @guard on FIELD_DEFINITION type Query { n: Int! @guard }", rt.Query("n", count))
	rt.MustNewExecutableSchema("directive @limit on ARGUMENT_DEFINITION type Query { n(x:Int! @limit):Int! }", rt.Query("n", func(context.Context, struct{ X int }) (int, error) { return 1, nil }))
	rt.MustNewExecutableSchema("type Query { node:Node } interface Node{id:ID!} type Book implements Node{id:ID!}", rt.Query("node", func(context.Context, struct{}) (node, error) { return nil, nil }))
}

func stored() {
	const sdl = "enum State { OPEN } type Query { count:Int! } type Ticket { state(at:Int): State! }"
	type ticket struct{ State code }
	rt.MustNewExecutableSchema(sdl, rt.Query("count", count), rt.Enum[code]("State"), rt.Object[ticket]("Ticket"), rt.StoredField("Ticket", "state"))
	type wrongTicket struct{ State string }
	rt.MustNewExecutableSchema(sdl, rt.Query("count", count), rt.Enum[invalidCode]("State"), rt.Object[wrongTicket]("Ticket"), rt.StoredField("Ticket", "state"))
}

func methods() {
	const schema = "type Mutation { ping: Int } type Book { label(prefix: String!): String! }"
	rt.MustNewExecutableSchema(schema, rt.CallArgumentDirectivesWithNull(),
		rt.Mutation("ping", func(context.Context, struct{}) (*int, error) { return nil, nil }),
		rt.Object[book]("Book"),
		rt.Method("Book", "label", func(*book, int) string { return "" }))
}

func leaves() {
	const sdl = `
directive @goModel on ENUM | SCALAR
directive @guard on ENUM | SCALAR | FIELD_DEFINITION
enum State @goModel @guard { OPEN }
scalar Code @goModel @guard
type Query { count:Int! }`
	rt.MustNewExecutableSchema(sdl, rt.Query("count", count),
		rt.Enum[code]("State"), rt.Scalar[code]("Code"), rt.SkipDirective("guard"))
	rt.MustNewExecutableSchema(sdl, rt.Query("count", count),
		rt.Enum[code]("State"), rt.Scalar[code]("Code"), rt.Directive("guard", func(context.Context, any, graphql.Resolver, struct{}) (any, error) { return nil, nil }))
	rt.MustNewExecutableSchema(sdl, rt.Query("count", count), rt.Enum[code]("State"))
	rt.MustNewExecutableSchema(sdl, rt.Query("count", count), rt.Scalar[code]("Code"))
	rt.MustNewExecutableSchema(sdl, rt.Query("count", count),
		rt.ScalarFunc("State", graphql.MarshalString, graphql.UnmarshalString))
	rt.MustNewExecutableSchema(sdl, rt.Query("count", count),
		rt.ScalarFunc("Code", graphql.MarshalString, graphql.UnmarshalString))
}

func options() {
	rt.MustNewExecutableSchema(`
type Query { book:Book! labels:Labels }
type Book { id:ID! }
type Labels { text:String }`,
		rt.ValueObject[book]("Book"), rt.MapObject[map[string]any]("Labels"),
		rt.Query("book", rt.NoArgs(func(context.Context) (book, error) { return book{}, nil })),
		rt.Query("labels", rt.NoArgs(func(context.Context) (map[string]any, error) { return nil, nil })),
		rt.ComputedMethod("Book", "id", func(*book) (string, error) { return "", nil }),
		rt.OmitPanicHandler(), rt.Matrix("String", graphql.MarshalString), rt.Complexity(struct{}{}), rt.ValidationSchema(nil))
}

func generatedBinding(service func(context.Context, rt.FederationContext) (fedruntime.Service, error)) rt.Binding {
	return rt.Federation(service, nil)
}
