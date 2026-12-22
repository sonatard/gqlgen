// Package fieldtypes binds the Go types that gqlgen's model generator and
// existing models use beside the one registered for a whole schema.
package fieldtypes

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

// ID and Color have no methods, so ScalarFunc converts them.
type (
	ID    string
	Color string
)

// ItemID has its own codec.
type ItemID ID

func (id ItemID) MarshalGQL(w io.Writer) { graphql.MarshalString("item-" + string(id)).MarshalGQL(w) }

func (id *ItemID) UnmarshalGQL(v any) error {
	s, err := graphql.UnmarshalString(v)
	*id = ItemID(s)
	return err
}

// Maybe represents null without a pointer.
type Maybe[T ~string] struct {
	Value T
	Set   bool
}

func (m Maybe[T]) MarshalGQL(w io.Writer) {
	if !m.Set {
		graphql.Null.MarshalGQL(w)
		return
	}
	graphql.MarshalString(string(m.Value)).MarshalGQL(w)
}

func (m *Maybe[T]) UnmarshalGQL(v any) error {
	if v == nil {
		*m = Maybe[T]{}
		return nil
	}
	s, err := graphql.UnmarshalString(v)
	*m = Maybe[T]{T(s), true}
	return err
}

type Detail struct{ Note string }

type ItemInput struct {
	ID       ItemID
	ParentID *ItemID
	Owner    ID
	Color    Maybe[Color]
	Label    string
	Count    *int
	At       *time.Time
	Detail   *Detail
	Extra    Detail
	Details  []Detail
}

type Item struct {
	ID       ItemID
	ParentID *ItemID
	Owner    ID
	Color    Maybe[Color]
	Label    string
	Count    *int
	At       *time.Time
	Note     string
}

const path = "github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/fieldtypes."

const prelude = `
directive @goField(type: String, forceResolver: Boolean) on FIELD_DEFINITION | INPUT_FIELD_DEFINITION
directive @goModel(model: String) on OBJECT | INPUT_OBJECT | SCALAR | ENUM
directive @goEnum(value: String) on ENUM_VALUE
directive @goTag(key: String!, value: String) on FIELD_DEFINITION | INPUT_FIELD_DEFINITION
scalar Time
enum Color @goModel(model: "Color") { RED @goEnum(value: "Red") BLUE }
type Query { item(id: ID!, input: ItemInput!): Item! first(color: Color): ID! }
input Detail { note: String! }
`

const fields = `
  id: ID! @goField(type: "` + path + `ItemID")
  parentID: ID @goField(type: "*` + path + `ItemID") @goTag(key: "db")
  owner: ID @goField(type: "` + path + `ID")
  color: Color
  label: String
  count: Int!
  at: Time!
`

const schema = prelude + `
input ItemInput @goModel(model: "ItemInput") {` + fields + ` detail: Detail! extra: Detail details: [Detail!]! }
type Item {` + fields + ` note: String! computed: ID @goField(type: "*` + path + `ItemID", forceResolver: true) }
`

func text[T ~string](v T) graphql.Marshaler { return graphql.MarshalString(string(v)) }

func parse[T ~string](v any) (T, error) {
	s, err := graphql.UnmarshalString(v)
	return T(s), err
}

type args struct {
	ID    ID
	Input ItemInput
}

func item(_ context.Context, a args) (*Item, error) {
	in := a.Input
	note := fmt.Sprintf("%s %s %s %d", a.ID, in.Detail.Note, in.Extra.Note, len(in.Details))
	return &Item{in.ID, in.ParentID, in.Owner, in.Color, in.Label, in.Count, in.At, note}, nil
}

func first(_ context.Context, a struct{ Color *Color }) (ItemID, error) { return ItemID(*a.Color), nil }

func computed(_ context.Context, i *Item) (*ID, error) { return &i.Owner, nil }

// Valid executes with every field type above.
func Valid() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(schema,
		runtime.ScalarFunc("ID", text[ID], parse[ID]),
		runtime.ScalarFunc("Color", text[Color], parse[Color]),
		runtime.ScalarFunc("Time", graphql.MarshalTime, graphql.UnmarshalTime),
		runtime.Input[Detail]("Detail"),
		runtime.Input[ItemInput]("ItemInput"),
		runtime.Object[Item]("Item"),
		runtime.Computed("Item", "computed", computed),
		runtime.Query("item", item),
		runtime.Query("first", first))
}

type wrong struct{ Label int }

// Mismatch stores a type that cannot hold the field.
func Mismatch() {
	runtime.MustNewExecutableSchema("type Item { label: String } type Query { item: Item }",
		runtime.Object[wrong]("Item"),
		runtime.Query("item", runtime.NoArgs(func(context.Context) (*wrong, error) { return nil, nil })))
}

// MissingPointer stores a value where @goField asks for a pointer.
func MissingPointer() {
	type item struct{ ID ItemID }
	runtime.MustNewExecutableSchema(`directive @goField(type: String) on FIELD_DEFINITION
type Item { query:Query! other:Query! id: ID @goField(type: "*github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/fieldtypes.ItemID") } type Query { item: Item }`,
		runtime.Object[item]("Item"),
		runtime.QueryReference[struct{}]("Item", "query"),
		runtime.BatchQueryReference[struct{}]("Item", "other"),
		runtime.Query("item", runtime.NoArgs(func(context.Context) (*item, error) { return nil, nil })))
}
