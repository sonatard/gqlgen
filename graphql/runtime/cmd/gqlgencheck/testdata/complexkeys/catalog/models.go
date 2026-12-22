package catalog

import (
	"context"

	"github.com/99designs/gqlgen/graphql/runtime"
)

type Shop struct{ ID string }
type Product struct {
	Shop *Shop
	Code string
	SKU  int
}
type Compound struct{ ShopID, Code string }
type SKU struct{ SKU int }

func Lookup[A any](context.Context, A) (*Product, error) { return nil, nil }
func Bindings() []runtime.Binding {
	return []runtime.Binding{
		runtime.Object[Shop]("Shop"),
		runtime.EntityKeys("Product",
			runtime.Key("sku", Lookup[SKU]),
			runtime.Key("shop { id } code", Lookup[Compound])),
		runtime.Query("count", runtime.NoArgs(func(context.Context) (int, error) { return 0, nil })),
	}
}
