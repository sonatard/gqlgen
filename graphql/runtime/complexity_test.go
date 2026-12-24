package runtime_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql/runtime"
)

type (
	costItem struct {
		LowCost int
		Other   int
	}
	costRoot struct{}
)

func (r costRoot) Query() costRoot                       { return r }
func (costRoot) Item(context.Context) (*costItem, error) { return &costItem{}, nil }

// The ComplexityRoot has the names that the fields have in Go, which are not always those of
// the schema in another case.
func TestComplexityOfFieldsWithOtherNamesInGo(t *testing.T) {
	var complexity struct {
		Item struct{ LowCost, Other func(int) int }
	}
	complexity.Item.LowCost = func(int) int { return 10 }
	complexity.Item.Other = func(int) int { return 20 }
	e := runtime.MustNewExecutableSchema(
		"type Query{item:Item!} type Item{low_cost:Int! renamed:Int!}",
		runtime.FieldName("Item", "renamed", "Other"),
		runtime.Resolvers(costRoot{}),
		runtime.Complexity(&complexity),
	)
	for field, want := range map[string]int{"low_cost": 10, "renamed": 20} {
		got, ok := e.Complexity(t.Context(), "Item", field, 0, nil)
		require.True(t, ok, field)
		require.Equal(t, want, got, field)
	}
}
