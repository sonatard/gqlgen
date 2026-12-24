package tablemode_test

import (
	"context"
	_ "embed"
	"testing"

	"github.com/stretchr/testify/require"

	amodel "github.com/99designs/gqlgen/codegen/testserver/tablemode/aliases/a/model"
	bmodel "github.com/99designs/gqlgen/codegen/testserver/tablemode/aliases/b/model"
	aliases "github.com/99designs/gqlgen/codegen/testserver/tablemode/aliases/functions"
	batchfs "github.com/99designs/gqlgen/codegen/testserver/tablemode/batchfs/functions"
	animal "github.com/99designs/gqlgen/codegen/testserver/tablemode/batchfs/model"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/batchglobal/model"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/batchresolvers"
	caseargs "github.com/99designs/gqlgen/codegen/testserver/tablemode/caseargs/functions"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/models"
	noquery "github.com/99designs/gqlgen/codegen/testserver/tablemode/noquery/functions"
	querytype "github.com/99designs/gqlgen/codegen/testserver/tablemode/querytype/functions"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/resolvers"
	withnull "github.com/99designs/gqlgen/codegen/testserver/tablemode/withnull/functions"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

//go:embed noquery/schema.graphql
var noquerySDL string

func noqueryRuntime() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		noquerySDL,
		runtime.Mutation(
			"ping",
			func(ctx context.Context, _ struct{}) (*int, error) { return noquery.Resolver{}.Ping(ctx) },
		),
	)
}

//go:embed querytype/schema.graphql
var querytypeSDL string

func querytypeRuntime() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		querytypeSDL,
		runtime.Mutation(
			"ping",
			func(ctx context.Context, _ struct{}) (*int, error) { return querytype.Resolver{}.Ping(ctx) },
		),
	)
}

//go:embed caseargs/schema.graphql
var caseargsSDL string

func caseargsRuntime() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		caseargsSDL,
		runtime.Object[models.CaseArgs]("CaseArgs"),
		runtime.Query("caseArgs", func(ctx context.Context, _ struct{}) (*models.CaseArgs, error) {
			return caseargs.Resolver{}.CaseArgs(ctx)
		}),
		runtime.Method(
			"CaseArgs",
			"f",
			func(obj *models.CaseArgs, id string) string { return obj.F(id, id) },
		),
	)
}

//go:embed withnull/schema.graphql
var withnullSDL string

func withnullRuntime() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		withnullSDL,
		runtime.CallArgumentDirectivesWithNull(),
		runtime.Directive(
			"fromContext",
			func(ctx context.Context, obj any, next graphql.Resolver, _ struct{}) (any, error) {
				return resolvers.FromContext(ctx, obj, next)
			},
		),
		runtime.Query(
			"posts",
			func(ctx context.Context, a struct{ AuthorID *string }) (*string, error) {
				return withnull.Resolver{}.Posts(ctx, a.AuthorID)
			},
		),
	)
}

//go:embed batchglobal/schema.graphql
var batchglobalSDL string

func batchglobalRuntime() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		batchglobalSDL,
		runtime.Object[model.User](
			"User",
		),
		runtime.Object[model.Post]("Post"),
		runtime.Object[model.Author]("Author"),
		runtime.Query("users", func(ctx context.Context, _ struct{}) ([]*model.User, error) {
			return batchresolvers.GlobalQuery{}.Users(ctx)
		}),
		runtime.Batch("User", "posts", batchresolvers.GlobalUser{}.Posts),
		runtime.Batch("Post", "author", batchresolvers.GlobalPost{}.Author),
	)
}

//go:embed aliases/schema.graphql
var aliasesSDL string

func aliasesRuntime() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		aliasesSDL,
		runtime.Input[amodel.Input]("AInput"),
		runtime.Input[bmodel.Input]("BInput"),
		runtime.Directive(
			"retypeInput",
			func(ctx context.Context, obj any, next graphql.Resolver, _ struct{}) (any, error) {
				return resolvers.Retype(ctx, obj, next)
			},
		),
		runtime.Query(
			"a",
			func(ctx context.Context, a struct{ In *amodel.Input }) (*string, error) {
				return aliases.Resolver{}.A(ctx, a.In)
			},
		),
		runtime.Query(
			"b",
			func(ctx context.Context, a struct{ In *bmodel.Input }) (*string, error) {
				return aliases.Resolver{}.B(ctx, a.In)
			},
		),
	)
}

//go:embed batchfs/a_animal.graphql
var animalSDL string

//go:embed batchfs/b_cat.graphql
var catSDL string

func batchfsRuntime() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(animalSDL+"\n"+catSDL,
		runtime.Interface[animal.Animal]("Animal"),
		runtime.Object[animal.Dog]("Dog"),
		runtime.Object[animal.Cat]("Cat"),
		runtime.Query("animals", func(ctx context.Context, _ struct{}) ([]animal.Animal, error) {
			return batchresolvers.FSQuery{}.Animals(ctx)
		}),
		runtime.Batch("Dog", "batchProp", batchresolvers.FSDog{}.BatchProp),
		runtime.Batch("Cat", "batchProp", batchresolvers.FSCat{}.BatchProp))
}

func TestRuntimeAbstractBatchFragments(t *testing.T) {
	want, got := batchfs.NewSchema(), batchfsRuntime()
	for _, query := range []string{
		`{ animals { ... on Dog { result: batchProp } } }`,
		`{ animals { ...DogFields } } fragment DogFields on Dog { result: batchProp }`,
	} {
		req := request{query: query}
		expected := run(t, want, req)
		require.Contains(t, expected, "batch Dog.batchProp [d1 d2 d3]")
		require.Equal(t, expected, run(t, got, req))
	}
}

func noqueryAuto() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(noquerySDL, runtime.Resolvers(noquery.Resolver{}))
}

func querytypeAuto() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(querytypeSDL, runtime.Resolvers(querytype.Resolver{}))
}

func caseargsAuto() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		caseargsSDL,
		runtime.Object[models.CaseArgs]("CaseArgs"),
		runtime.Resolvers(caseargs.Resolver{}),
		runtime.Method(
			"CaseArgs",
			"f",
			func(obj *models.CaseArgs, id string) string { return obj.F(id, id) },
		),
	)
}

func withnullAuto() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		withnullSDL,
		runtime.Resolvers(withnull.Resolver{}),
		runtime.CallArgumentDirectivesWithNull(),
		runtime.Directives(withnull.DirectiveRoot{FromContext: resolvers.FromContext}),
	)
}

func aliasesAuto() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		aliasesSDL,
		runtime.Resolvers(aliases.Resolver{}),
		runtime.Directives(aliases.DirectiveRoot{RetypeInput: resolvers.Retype}),
	)
}

func batchfsAuto() graphql.ExecutableSchema {
	return runtime.MustNewExecutableSchema(
		animalSDL+"\n"+catSDL,
		runtime.Resolvers(batchfs.Resolver{}),
		runtime.Interface[animal.Animal]("Animal"),
		runtime.Object[animal.Dog]("Dog"),
		runtime.Object[animal.Cat]("Cat"),
		runtime.Batch("Dog", "batchProp", batchresolvers.FSDog{}.BatchProp),
		runtime.Batch("Cat", "batchProp", batchresolvers.FSCat{}.BatchProp),
	)
}
