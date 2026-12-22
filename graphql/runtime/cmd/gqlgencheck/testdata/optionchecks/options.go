package optionchecks

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

type Item struct {
	ID        string
	CreatedAt string
	Title     string
	Owner     int
	Category  string `gqlgen:"kind,omitempty"`
	Kind      int
}

type Filter struct {
	OwnerID string
	Title   string
}

const prelude = `
directive @goField(name:String forceResolver:Boolean) on FIELD_DEFINITION | INPUT_FIELD_DEFINITION
directive @publish(topic:String!) on OBJECT | FIELD_DEFINITION
type Query { item(filter:Filter! dry_run:Boolean!):Item! @publish(topic:"root") }
type Item @publish(topic:"item") {
  id:ID!
  created_at:String!
  label:String! @goField(name:"Title")
  kind:String!
}
`

const sdl = prelude + `input Filter { owner_id:ID! label:String! @goField(name:"Title") }`

type args struct {
	Filter Filter
	DryRun bool
}

func item(_ context.Context, a args) (*Item, error) {
	return &Item{ID: a.Filter.OwnerID, CreatedAt: "now", Title: a.Filter.Title, Category: "k"}, nil
}

func Valid() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(sdl,
		runtime.WorkerLimit(4),
		runtime.StructTag("gqlgen"),
		runtime.SkipDirective("publish"),
		runtime.Object[Item]("Item"),
		runtime.Input[Filter]("Filter"),
		runtime.Query("item", item))
}

func WrongName() {
	runtime.MustNewExecutableSchema(sdl,
		runtime.StructTag("gqlgen"),
		runtime.SkipDirective("publish"),
		runtime.FieldName("Item", "label", "Absent"),
		runtime.Object[Item]("Item"),
		runtime.Input[Filter]("Filter"),
		runtime.Query("item", item))
}

func WrongType() {
	runtime.MustNewExecutableSchema(sdl,
		runtime.StructTag("gqlgen"),
		runtime.SkipDirective("publish"),
		runtime.FieldName("Item", "label", "Owner"),
		runtime.Object[Item]("Item"),
		runtime.Input[Filter]("Filter"),
		runtime.Query("item", item))
}

func Unused() {
	runtime.MustNewExecutableSchema(sdl,
		runtime.StructTag("gqlgen"),
		runtime.SkipDirective("publish"),
		runtime.FieldName("Item", "label", "Title"),
		runtime.Object[Item]("Item"),
		runtime.Computed("Item", "label", func(context.Context, *Item) (string, error) { return "", nil }),
		runtime.Input[Filter]("Filter"),
		runtime.Query("item", item))
}

func UnknownField() {
	runtime.MustNewExecutableSchema(sdl,
		runtime.StructTag("gqlgen"),
		runtime.SkipDirective("publish"),
		runtime.FieldName("Item", "absent", "Title"),
		runtime.Object[Item]("Item"),
		runtime.Input[Filter]("Filter"),
		runtime.Query("item", item))
}

func SkippedLink() {
	runtime.MustNewExecutableSchema(sdl,
		runtime.StructTag("gqlgen"),
		runtime.SkipDirective("publish"),
		runtime.SkipDirective("goField"),
		runtime.FieldName("Item", "label", "Title"),
		runtime.FieldName("Filter", "label", "Title"),
		runtime.Object[Item]("Item"),
		runtime.Input[Filter]("Filter"),
		runtime.Query("item", item))
}
