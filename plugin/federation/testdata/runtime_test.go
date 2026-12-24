// Copied into package federation after generating the missing fixtures.
package federation

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/client"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/99designs/gqlgen/plugin/federation/test_data/model2"
	allthethings "github.com/99designs/gqlgen/plugin/federation/testdata/allthethings/generated"
	allmodel "github.com/99designs/gqlgen/plugin/federation/testdata/allthethings/model"
	computedResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/computedrequires"
	computed "github.com/99designs/gqlgen/plugin/federation/testdata/computedrequires/generated"
	entities "github.com/99designs/gqlgen/plugin/federation/testdata/entities/generated"
	entitydirectives "github.com/99designs/gqlgen/plugin/federation/testdata/entitydirectives/generated"
	entityinterfaces "github.com/99designs/gqlgen/plugin/federation/testdata/entityinterfaces/generated"
	resolverResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/entityresolver"
	resolver "github.com/99designs/gqlgen/plugin/federation/testdata/entityresolver/generated"
	preloadedResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/entityresolverpreloaded"
	preloaded "github.com/99designs/gqlgen/plugin/federation/testdata/entityresolverpreloaded/generated"
	explicitResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/explicitrequires"
	explicit "github.com/99designs/gqlgen/plugin/federation/testdata/explicitrequires/generated"
	federation2 "github.com/99designs/gqlgen/plugin/federation/testdata/federation2/generated"
	key "github.com/99designs/gqlgen/plugin/federation/testdata/interfaces/key/generated"
	unused_key "github.com/99designs/gqlgen/plugin/federation/testdata/interfaces/unused_key/generated"
	collisionResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/keycollision"
	collision "github.com/99designs/gqlgen/plugin/federation/testdata/keycollision/generated"
	mixedResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/mixedrequires"
	mixed "github.com/99designs/gqlgen/plugin/federation/testdata/mixedrequires/generated"
	multi "github.com/99designs/gqlgen/plugin/federation/testdata/multi/generated"
	perentityResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/perentity"
	perentity "github.com/99designs/gqlgen/plugin/federation/testdata/perentity/generated"
	entityReqResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/perentityexplicitrequires"
	entityReq "github.com/99designs/gqlgen/plugin/federation/testdata/perentityexplicitrequires/generated"
	entityFuncResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/perentityfunctionsyntax"
	entityFunc "github.com/99designs/gqlgen/plugin/federation/testdata/perentityfunctionsyntax/generated"
	entityLoadResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/perentitypreloaded"
	entityLoad "github.com/99designs/gqlgen/plugin/federation/testdata/perentitypreloaded/generated"
	perFieldResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/perfieldcomputed"
	perField "github.com/99designs/gqlgen/plugin/federation/testdata/perfieldcomputed/generated"
	schema "github.com/99designs/gqlgen/plugin/federation/testdata/schema/generated"
	subResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/subscriptioncontextfield"
	sub "github.com/99designs/gqlgen/plugin/federation/testdata/subscriptioncontextfield/generated"
	funcSyntaxResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/usefunctionsyntaxforexecutioncontext"
	funcSyntax "github.com/99designs/gqlgen/plugin/federation/testdata/usefunctionsyntaxforexecutioncontext/generated"
)

type allRoot struct {
	allthethings.EntityResolver
	allthethings.QueryResolver
}

func (r *allRoot) Entity() allthethings.EntityResolver { return r }
func (r *allRoot) Query() allthethings.QueryResolver   { return r }
func (*allRoot) FindHelloByName(_ context.Context, name string) (*allmodel.Hello, error) {
	return &allmodel.Hello{Name: name}, nil
}

type noKeyRoot struct{ entities.QueryResolver }

func (r *noKeyRoot) Query() entities.QueryResolver { return r }

type customRoot struct{ schema.CustomQueryResolver }

func (r *customRoot) CustomQuery() schema.CustomQueryResolver { return r }

type worldRoot struct {
	entityinterfaces.EntityResolver
}

func (r *worldRoot) Entity() entityinterfaces.EntityResolver { return r }
func (*worldRoot) FindWorldByID(_ context.Context, id string) (*entityinterfaces.World, error) {
	return &entityinterfaces.World{ID: id}, nil
}

type interfaceRoot struct{ key.EntityResolver }

func (r *interfaceRoot) Entity() key.EntityResolver { return r }
func (*interfaceRoot) FindWorldByName(_ context.Context, name string) (*key.World, error) {
	return &key.World{Name: name}, nil
}

type externalRoot struct {
	federation2.CustomQueryResolver
	federation2.ExternalExtensionResolver
}

func (r *externalRoot) Entity() federation2.EntityResolver                       { return r }
func (r *externalRoot) CustomQuery() federation2.CustomQueryResolver             { return r }
func (r *externalRoot) ExternalExtension() federation2.ExternalExtensionResolver { return r }

func (*externalRoot) FindExternalExtensionByUpc(
	_ context.Context,
	upc string,
) (*model2.ExternalExtension, error) {
	return &model2.ExternalExtension{UPC: upc}, nil
}

type multiRoot struct{}

func (r *multiRoot) Entity() multi.EntityResolver { return r }

func (*multiRoot) FindManyHelloByNames(
	_ context.Context,
	reps []*multi.HelloByNamesInput,
) ([]*multi.Hello, error) {
	return []*multi.Hello{{Name: reps[0].Name}}, nil
}

func TestFederationResponses(t *testing.T) {
	check := func(name string, s graphql.ExecutableSchema, rep map[string]any) {
		t.Run(name, func(t *testing.T) {
			srv := handler.New(s)
			srv.AddTransport(transport.POST{})
			srv.Use(extension.Introspection{})
			c := client.New(srv)
			var responses []*client.Response
			post := func(q string, opts ...client.Option) {
				t.Helper()
				resp, err := c.RawPost(q, opts...)
				require.NoError(t, err)
				require.Empty(t, resp.Errors, string(resp.Errors))
				responses = append(responses, resp)
			}
			post("{ _service { sdl } }")
			if rep != nil {
				post(
					"query($representations:[_Any!]!){_entities(representations:$representations){__typename}}",
					client.Var("representations", []map[string]any{rep}),
				)
			}
			got, err := json.Marshal(responses)
			require.NoError(t, err)
			file := name + ".json"
			if os.Getenv("FEDERATION_MODE") == "functions" {
				require.NoError(t, os.WriteFile(file, got, 0o600))
				return
			}
			want, err := os.ReadFile(file)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))
		})
	}
	entity := func(name, key string) map[string]any {
		return map[string]any{"__typename": name, key: "abc"}
	}
	check(
		"allthethings",
		allthethings.NewExecutableSchema(allthethings.Config{Resolvers: &allRoot{}}),
		entity("Hello", "name"),
	)
	check(
		"computedrequires",
		computed.NewExecutableSchema(computed.Config{Resolvers: &computedResolvers.Resolver{}}),
		entity("Hello", "name"),
	)
	check("entities", entities.NewExecutableSchema(entities.Config{Resolvers: &noKeyRoot{}}), nil)
	check(
		"entitydirectives",
		entitydirectives.NewExecutableSchema(
			entitydirectives.Config{Resolvers: &directiveResolvers{}},
		),
		entity("Person", "id"),
	)
	check(
		"entityinterfaces",
		entityinterfaces.NewExecutableSchema(entityinterfaces.Config{Resolvers: &worldRoot{}}),
		entity("World", "id"),
	)
	check(
		"entityresolver",
		resolver.NewExecutableSchema(resolver.Config{Resolvers: &resolverResolvers.Resolver{}}),
		entity("Hello", "name"),
	)
	check(
		"entityresolverpreloaded",
		preloaded.NewExecutableSchema(preloaded.Config{Resolvers: &preloadedResolvers.Resolver{}}),
		map[string]any{"__typename": "Product", "id": "abc", "category": "books"},
	)
	check(
		"explicitrequires",
		explicit.NewExecutableSchema(explicit.Config{Resolvers: &explicitResolvers.Resolver{}}),
		entity("Hello", "name"),
	)
	check(
		"federation2",
		federation2.NewExecutableSchema(federation2.Config{Resolvers: &externalRoot{}}),
		entity("ExternalExtension", "upc"),
	)
	check(
		"key",
		key.NewExecutableSchema(key.Config{Resolvers: &interfaceRoot{}}),
		entity("World", "name"),
	)
	check(
		"unused_key",
		unused_key.NewExecutableSchema(unused_key.Config{Resolvers: &struct{}{}}),
		nil,
	)
	check(
		"keycollision",
		collision.NewExecutableSchema(collision.Config{Resolvers: &collisionResolvers.Resolver{}}),
		map[string]any{"__typename": "Port", "id": "abc", "size": 2},
	)
	check(
		"mixedrequires",
		mixed.NewExecutableSchema(mixed.Config{Resolvers: &mixedResolvers.Resolver{}}),
		map[string]any{"__typename": "Planet", "name": "abc", "diameter": 3},
	)
	check(
		"multi",
		multi.NewExecutableSchema(multi.Config{Resolvers: &multiRoot{}}),
		entity("Hello", "name"),
	)
	check(
		"perentity",
		perentity.NewExecutableSchema(perentity.Config{Resolvers: &perentityResolvers.Resolver{}}),
		map[string]any{"__typename": "Port", "id": "abc", "size": 2},
	)
	check(
		"perentityexplicitrequires",
		entityReq.NewExecutableSchema(entityReq.Config{Resolvers: &entityReqResolvers.Resolver{}}),
		map[string]any{"__typename": "Planet", "name": "abc", "diameter": 3},
	)
	check(
		"perentityfunctionsyntax",
		entityFunc.NewExecutableSchema(
			entityFunc.Config{Resolvers: &entityFuncResolvers.Resolver{}},
		),
		map[string]any{"__typename": "Planet", "name": "abc", "diameter": 3},
	)
	check(
		"perentitypreloaded",
		entityLoad.NewExecutableSchema(
			entityLoad.Config{Resolvers: &entityLoadResolvers.Resolver{}},
		),
		map[string]any{"__typename": "Planet", "name": "abc", "diameter": 3},
	)
	check(
		"perfieldcomputed",
		perField.NewExecutableSchema(perField.Config{Resolvers: &perFieldResolvers.Resolver{}}),
		map[string]any{"__typename": "Product", "id": "abc", "category": "books"},
	)
	check("schema", schema.NewExecutableSchema(schema.Config{Resolvers: &customRoot{}}), nil)
	check(
		"subscriptioncontextfield",
		sub.NewExecutableSchema(sub.Config{Resolvers: &subResolvers.Resolver{}}),
		entity("Hello", "name"),
	)
	check(
		"usefunctionsyntaxforexecutioncontext",
		funcSyntax.NewExecutableSchema(
			funcSyntax.Config{
				Resolvers: &funcSyntaxResolvers.Resolver{},
			},
		),
		entity("Hello", "name"),
	)
}
