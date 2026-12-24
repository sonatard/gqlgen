package typedfields

import (
	"context"
	"io"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

type ID string

func (id ID) MarshalGQL(w io.Writer) { graphql.MarshalString("out-" + string(id)).MarshalGQL(w) }

func (id *ID) UnmarshalGQL(x any) error { *id = ID("in-" + x.(string)); return nil }

type Record struct{ ID ID }
type Filter struct{ ID ID }

const prelude = `
directive @goField(type:String) on FIELD_DEFINITION | INPUT_FIELD_DEFINITION
directive @guard(limit:Int!) on OBJECT | INTERFACE | FIELD_DEFINITION
type Query @guard(limit:2) { record(filter: Filter!): Record! }
input Filter { id: ID! @goField(type:"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/typedfields.ID") }
`

func guard(ctx context.Context, _ any, next graphql.Resolver, a struct{ Limit int64 }) (any, error) {
	return next(ctx)
}

func record(_ context.Context, a struct{ Filter Filter }) (*Record, error) {
	return &Record{a.Filter.ID}, nil
}

func Valid() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(prelude+`
type Record @guard(limit:1) { id: ID! @goField(type:"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/typedfields.ID") }`,
		runtime.ScalarFunc("Int", graphql.MarshalInt64, graphql.UnmarshalInt64),
		runtime.Directive("guard", guard),
		runtime.Object[Record]("Record"),
		runtime.Input[Filter]("Filter"),
		runtime.Query("record", record))
}

func Invalid() {
	runtime.MustNewExecutableSchema(prelude+`type Record {id: ID! @goField(type:"other.ID")}`,
		runtime.ScalarFunc("Int", graphql.MarshalInt64, graphql.UnmarshalInt64),
		runtime.Directive("guard", guard),
		runtime.Object[Record]("Record"),
		runtime.Input[Filter]("Filter"),
		runtime.Query("record", record))
}

func MissingGuard() {
	runtime.MustNewExecutableSchema("directive @guard on OBJECT type Query @guard {ok:Boolean!}",
		runtime.Query("ok", runtime.NoArgs(func(context.Context) (bool, error) { return true, nil })))
}
