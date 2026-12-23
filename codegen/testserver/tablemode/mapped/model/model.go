package model

import (
	"context"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/models"
	"github.com/99designs/gqlgen/graphql"
)

type Level int

const Low = 1

var High Level = 2

type Choice struct {
	Optional graphql.Omittable[*Token]
	ID       *ID
	Result   *Result
	Token    *Token
	Plain    string
	Level    *Level
	Access   *models.Role
}

type Query struct{}

type (
	ID        string
	Token     string
	Result    string
	ShopifyID string
)

func MarshalShopifyID(v ShopifyID) graphql.Marshaler {
	return graphql.MarshalString("shop:" + string(v))
}

func UnmarshalShopifyID(v any) (ShopifyID, error) {
	s, err := graphql.UnmarshalString(v)
	return ShopifyID(s), err
}

type (
	Node   interface{ IsNode() }
	Record struct {
		Count   int64
		Other   string
		ID      ID
		Plain   string
		Result  Result
		Token   Token
		Display string
	}
)

func (*Record) IsNode() {}

func (Query) Record(
	_ context.Context,
	id ID,
	token Token,
	result Result,
	input Choice,
) (Node, error) {
	display := "nil"
	if input.ID != nil {
		display = string(*input.ID)
	}
	if opt, set := input.Optional.ValueOK(); set {
		display = "null"
		if opt != nil {
			display = string(*opt)
		}
	}
	return &Record{
		ID:      id,
		Plain:   input.Plain,
		Result:  result,
		Token:   token,
		Display: display,
		Other:   "second",
		Count:   42,
	}, nil
}
func (Query) Count(context.Context) (int, error)                      { return 12, nil }
func (Query) Ids(_ context.Context, ids []*ID) ([]*ID, error)         { return ids, nil }
func (Query) Shop(_ context.Context, id ShopifyID) (ShopifyID, error) { return id, nil }

func (Query) Access(
	_ context.Context,
	value *models.Role,
) (*models.Role, error) {
	return value, nil
}

func (Query) Levels(_ context.Context, values []Level) ([]Level, error) { return values, nil }

func (Query) Choose(_ context.Context, input Choice) (*Level, error) { return input.Level, nil }

func (Query) Unknown(context.Context) (models.Role, error) { return models.RoleGuest, nil }
