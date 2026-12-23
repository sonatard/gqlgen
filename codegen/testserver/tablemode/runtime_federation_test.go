package tablemode_test

import (
	"context"
	_ "embed"
	"strings"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/federation/fedresolvers"
	fed "github.com/99designs/gqlgen/codegen/testserver/tablemode/federation/functions"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/federation/model"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/resolvers"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/plugin/federation/fedruntime"
)

//go:embed federation/schema.graphql
var federationSDL string

func federationRuntime() graphql.ExecutableSchema {
	return federationBinding(runtime.Query("ping", runtime.NoArgs(fedresolvers.Query{}.Ping)))
}

func federationAuto() graphql.ExecutableSchema {
	return federationBinding(runtime.Resolvers(fed.Resolver{}))
}

func federationBinding(b runtime.Binding) graphql.ExecutableSchema {
	e, p := fedresolvers.Entity{}, fedresolvers.Product{}
	// The generator normalizes the line endings that Windows checkouts have.
	sdl := strings.ReplaceAll(federationSDL, "\r\n", "\n")
	return runtime.MustNewFederatedSchemaFor[fedruntime.Entity](
		sdl, b,
		runtime.Directive("upper", simpleDirective(resolvers.Upper)),
		runtime.Entity("Hello", e.FindHelloByName),
		runtime.EntityKeys(
			"World",
			runtime.Key(
				"hello { name } foo",
				func(ctx context.Context, a struct{ HelloName, Foo string }) (*model.World, error) {
					return e.FindWorldByHelloNameAndFoo(ctx, a.HelloName, a.Foo)
				},
			),
			runtime.Key(
				"bar",
				func(ctx context.Context, a struct{ Bar int }) (*model.World, error) {
					return e.FindWorldByBar(ctx, a.Bar)
				},
			),
		),
		runtime.Entity("Planet", e.FindPlanetByName),
		runtime.ComputedMethod(
			"Planet",
			"size",
			func(p *model.Planet) (int, error) { return p.Size(), nil },
		),
		runtime.EntityBatch("MultiHello", e.FindManyMultiHelloByNames),
		runtime.EntityBatch("Product", e.FindManyProductByIDs),
		runtime.InterfaceEntity("Node", e.FindNodeByID),
		runtime.Entity("Item", e.FindItemByID),
		runtime.Resolver(
			"Product",
			"tax",
			func(ctx context.Context, obj *model.Product, _ struct{}) (*int, error) {
				// The argument directive already selected this representation.
				requires, _ := graphql.GetFieldContext(ctx).Args["_federationRequires"].(map[string]any)
				return p.Tax(ctx, obj, requires)
			},
		),
		runtime.Batch(
			"Product",
			"discount",
			func(ctx context.Context, objs []*model.Product) ([]*int, error) {
				var indices map[int]int
				if g, ok := graphql.BatchParentsFor[*model.Product](ctx, "Product"); ok {
					indices = g.IndexMap
				}
				requires, err := graphql.FederationRequiresForBatch(ctx, len(objs), indices)
				if err != nil {
					return nil, err
				}
				return p.Discount(ctx, objs, requires)
			},
		),
	)
}
