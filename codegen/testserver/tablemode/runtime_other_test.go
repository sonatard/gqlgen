package tablemode_test

import (
	"context"
	_ "embed"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	batchglobalfn "github.com/99designs/gqlgen/codegen/testserver/tablemode/batchglobal/functions"
	globalmodel "github.com/99designs/gqlgen/codegen/testserver/tablemode/batchglobal/model"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/batchresolvers"
	batchvaluesfn "github.com/99designs/gqlgen/codegen/testserver/tablemode/batchvalues/functions"
	values "github.com/99designs/gqlgen/codegen/testserver/tablemode/batchvalues/model"
	introspected "github.com/99designs/gqlgen/codegen/testserver/tablemode/introspected/functions"
	linked "github.com/99designs/gqlgen/codegen/testserver/tablemode/linked/functions"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/linked/model"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/listbench"
	listbenchfn "github.com/99designs/gqlgen/codegen/testserver/tablemode/listbench/functions"
	product "github.com/99designs/gqlgen/codegen/testserver/tablemode/listbench/model"
	noquery "github.com/99designs/gqlgen/codegen/testserver/tablemode/noquery/functions"
	omitpanic "github.com/99designs/gqlgen/codegen/testserver/tablemode/omitpanic/functions"
	panicmodels "github.com/99designs/gqlgen/codegen/testserver/tablemode/omitpanic/models"
	rebound "github.com/99designs/gqlgen/codegen/testserver/tablemode/rebound/functions"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/rebound/scalars"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/resolvers"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

func overrideRuntime(schema *ast.Schema) graphql.ExecutableSchema {
	return overrideBinding(
		schema,
		runtime.Mutation("ping", runtime.NoArgs(noquery.Resolver{}.Ping)),
	)
}

func overrideAuto(schema *ast.Schema) graphql.ExecutableSchema {
	return overrideBinding(schema, runtime.Resolvers(noquery.Resolver{}))
}

func overrideBinding(schema *ast.Schema, b runtime.Binding) graphql.ExecutableSchema {
	// The generator synthesizes an empty query root when only Mutation exists.
	execution := gqlparser.MustLoadSchema(&ast.Source{Input: noquerySDL})
	execution.Query = &ast.Definition{Kind: ast.Object, Name: "Query"}
	execution.Query.Fields = ast.FieldList{
		schema.Query.Fields.ForName("__schema"),
		schema.Query.Fields.ForName("__type"),
	}
	execution.Types["Query"] = execution.Query
	return runtime.MustLinkSchema(execution, runtime.ValidationSchema(schema), b)
}

//go:embed linked/schema.graphql
var linkedSDL string

func linkedRuntime() graphql.ExecutableSchema {
	r := linked.Resolver{}
	return runtime.MustLinkSchema(
		guardedSchema(linkedSDL),
		runtime.ValidationSchema(gqlparser.MustLoadSchema(&ast.Source{Input: linkedSDL})),
		runtime.Directive("upper", simpleDirective(resolvers.Upper)),
		runtime.Object[model.Subscription]("Subscription"),
		runtime.ComputedMethod("Subscription", "fail", (*model.Subscription).Fail),
		runtime.Query("pluginRequired", runtime.NoArgs(r.PluginRequired)),
		runtime.Query("name", runtime.NoArgs(r.Name)),
		runtime.Query(
			"plan",
			func(ctx context.Context, a struct{ ID string }) (*model.Subscription, error) {
				return r.Plan(ctx, a.ID)
			},
		),
		runtime.Mutation("ping", runtime.NoArgs(r.Ping)),
	)
}

//go:embed introspected/schema.graphql
var introspectedSDL string

func introspectedRuntime() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		introspectedSDL,
		runtime.Directive("seen", simpleDirective(resolvers.Seen)),
		runtime.Query("a", runtime.NoArgs(introspected.Resolver{}.A)),
	)
}

//go:embed rebound/schema.graphql
var reboundSDL string

func reboundRuntime() graphql.ExecutableSchema {
	r := rebound.Resolver{}
	return runtime.MustNewExecutableSchema(
		reboundSDL,
		runtime.ScalarFunc("String", scalars.MarshalString, scalars.UnmarshalString),
		runtime.ScalarFunc("Boolean", scalars.MarshalBoolean, scalars.UnmarshalBoolean),
		runtime.Query("name", runtime.NoArgs(r.Name)),
		runtime.Query("old", runtime.NoArgs(r.Old)),
		runtime.Query(
			"flag",
			func(ctx context.Context, a struct{ On *bool }) (*bool, error) { return r.Flag(ctx, a.On) },
		),
	)
}

//go:embed batchvalues/schema.graphql
var batchvaluesSDL string

func batchvaluesRuntime() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		batchvaluesSDL,
		runtime.ValueObject[values.User](
			"User",
		),
		runtime.ValueObject[values.Post]("Post"),
		runtime.Object[values.Author]("Author"),
		runtime.Query(
			"users",
			runtime.NoArgs(batchresolvers.ValuesQuery{}.Users),
		),
		runtime.Batch("Post", "author", batchresolvers.ValuesPost{}.Author),
	)
}

//go:embed listbench/schema.graphql
var listbenchSDL string

//go:embed omitpanic/schema.graphql
var omitPanicSDL string

func omitPanicRuntime() graphql.ExecutableSchema {
	r := omitpanic.Resolver{}
	return runtime.MustNewExecutableSchema(
		omitPanicSDL,
		runtime.OmitPanicHandler(),
		runtime.Scalar[panicmodels.Boom]("Boom"),
		runtime.Object[panicmodels.Holder]("Holder"),
		runtime.Query("ok", runtime.NoArgs(r.Ok)),
		runtime.Mutation("panics", runtime.NoArgs(r.Panics)),
		runtime.Mutation(
			"parses",
			func(ctx context.Context, a struct{ V *panicmodels.Boom }) (*string, error) {
				return r.Parses(ctx, a.V)
			},
		),
		runtime.Mutation(
			"holder",
			func(ctx context.Context, a struct{ Value panicmodels.Boom }) (*panicmodels.Holder, error) {
				return r.Holder(ctx, a.Value)
			},
		),
	)
}

func listbenchRuntime() graphql.ExecutableSchema {
	type first struct{ First int }
	q, p, v := listbench.Query{}, listbench.Product{}, listbench.Variant{}
	return runtime.MustNewExecutableSchema(
		listbenchSDL,
		runtime.Object[product.ProductConnection](
			"ProductConnection",
		),
		runtime.Object[product.Product]("Product"),
		runtime.Object[product.VariantConnection](
			"VariantConnection",
		),
		runtime.Object[product.Variant]("Variant"),
		runtime.Object[product.PageInfo]("PageInfo"),
		runtime.ValueObject[product.Money]("Money"),
		runtime.Enum[product.Status]("Status"),
		runtime.Enum[product.CurrencyCode]("CurrencyCode"),
		runtime.Directive(
			"hasRole",
			func(ctx context.Context, obj any, next graphql.Resolver, a struct{ Roles []string }) (any, error) {
				return listbench.HasRole(ctx, obj, next, a.Roles)
			},
		),
		runtime.Query(
			"products",
			func(ctx context.Context, a first) (*product.ProductConnection, error) {
				return q.Products(ctx, a.First)
			},
		),
		runtime.Resolver(
			"Product",
			"variants",
			func(ctx context.Context, obj *product.Product, a first) (*product.VariantConnection, error) {
				return p.Variants(ctx, obj, a.First)
			},
		),
		runtime.Resolver("Product", "title", noFieldArgs(p.Title)),
		runtime.Resolver("Product", "description", noFieldArgs(p.Description)),
		runtime.Resolver("Product", "vendor", noFieldArgs(p.Vendor)),
		runtime.Resolver("Product", "tags", noFieldArgs(p.Tags)),
		runtime.Resolver("Product", "totalVariants", noFieldArgs(p.TotalVariants)),
		runtime.Resolver("Variant", "title", noFieldArgs(v.Title)),
		runtime.Resolver("Variant", "barcode", noFieldArgs(v.Barcode)),
		runtime.Resolver("Variant", "stock", noFieldArgs(v.Stock)),
	)
}

func noFieldArgs[P, R any](
	fn func(context.Context, *P) (R, error),
) func(context.Context, *P, struct{}) (R, error) {
	return func(ctx context.Context, p *P, _ struct{}) (R, error) { return fn(ctx, p) }
}

func batchglobalAuto() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		batchglobalSDL,
		runtime.Resolvers(batchglobalfn.Resolver{}),
		runtime.Object[globalmodel.Post]("Post"),
		runtime.Object[globalmodel.Author]("Author"),
		runtime.Batch("User", "posts", batchresolvers.GlobalUser{}.Posts),
		runtime.Batch("Post", "author", batchresolvers.GlobalPost{}.Author),
	)
}

func batchvaluesAuto() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		batchvaluesSDL,
		runtime.Resolvers(batchvaluesfn.Resolver{}),
		runtime.ValueObject[values.User]("User"),
		runtime.ValueObject[values.Post]("Post"),
		runtime.Object[values.Author]("Author"),
		runtime.Batch("Post", "author", batchresolvers.ValuesPost{}.Author),
	)
}

func linkedAuto() graphql.ExecutableSchema {
	return runtime.MustLinkSchema(
		guardedSchema(linkedSDL),
		runtime.ValidationSchema(gqlparser.MustLoadSchema(&ast.Source{Input: linkedSDL})),
		runtime.Resolvers(linked.Resolver{}),
		runtime.Directives(linked.DirectiveRoot{Upper: resolvers.Upper}),
	)
}

func introspectedAuto() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		introspectedSDL,
		runtime.Resolvers(introspected.Resolver{}),
		runtime.Directives(introspected.DirectiveRoot{Seen: resolvers.Seen}),
	)
}

func reboundAuto() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		reboundSDL,
		runtime.Resolvers(rebound.Resolver{}),
		runtime.ScalarFunc("String", scalars.MarshalString, scalars.UnmarshalString),
		runtime.ScalarFunc("Boolean", scalars.MarshalBoolean, scalars.UnmarshalBoolean),
	)
}

func listbenchAuto() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		listbenchSDL,
		runtime.Resolvers(listbenchfn.Resolver{}),
		runtime.Directives(listbenchfn.DirectiveRoot{HasRole: listbench.HasRole}),
		runtime.ValueObject[product.Money]("Money"),
		runtime.Enum[product.Status]("Status"),
		runtime.Enum[product.CurrencyCode]("CurrencyCode"),
	)
}
