package runtime_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/federation/fedresolvers"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/federation/model"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/federation/table"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/resolvers"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime"
)

// These types and lookups are shared with the generated Federation 2 server.
// Only the types involved in the comparison are registered at runtime.
const worldsSDL = `
extend schema @link(url:"https://specs.apollo.dev/federation/v2.3",import:["@key","@external","@requires"])
directive @upper on FIELD_DEFINITION
type Query { ping:String }
type Hello @key(fields:"name"){name:String! greeting:String! @upper}
type Planet @key(fields:"name"){
 name:String!
 diameter:Int! @external
 size:Int! @requires(fields:"diameter")
}
type World @key(fields:"hello {name} foo") @key(fields:"bar"){
 foo:String!
 bar:Int!
 hello:Hello
}
`

type (
	worldKey struct{ Foo, HelloName string }
	barKey   struct{ Bar int }
)

func worldModes() map[string]*executor.Executor {
	r := fedresolvers.Entity{}
	e := runtime.MustNewFederatedSchema(
		worldsSDL,
		runtime.Query(
			"ping",
			func(ctx context.Context, _ struct{}) (*string, error) { return fedresolvers.Query{}.Ping(ctx) },
		),
		runtime.Directive(
			"upper",
			func(ctx context.Context, obj any, next graphql.Resolver, _ struct{}) (any, error) {
				return resolvers.Upper(ctx, obj, next)
			},
		),
		runtime.Entity("Hello", r.FindHelloByName),
		runtime.Entity("Planet", r.FindPlanetByName),
		runtime.Computed(
			"Planet",
			"size",
			func(_ context.Context, p *model.Planet) (int, error) { return p.Size(), nil },
		),
		runtime.EntityKeys(
			"World",
			runtime.Key(
				"bar",
				func(ctx context.Context, k barKey) (*model.World, error) { return r.FindWorldByBar(ctx, k.Bar) },
			),
			runtime.Key(
				"hello { name } foo",
				func(ctx context.Context, k worldKey) (*model.World, error) {
					return r.FindWorldByHelloNameAndFoo(ctx, k.HelloName, k.Foo)
				},
			),
		),
	)
	return map[string]*executor.Executor{
		"table":   executor.New(table.NewSchema()),
		"runtime": executor.New(e),
	}
}

const mixedKeys = `{_entities(representations:[
 {__typename:"World",hello:{name:"A"},foo:"ab",bar:9}
 {__typename:"World",bar:7}
 {__typename:"World",hello:null,bar:3}
 {__typename:"Hello",name:"Bob"}
 ]){__typename ... on World{foo bar hello{name}} ... on Hello{greeting}}}`

func TestEntityKeys(t *testing.T) {
	m := worldModes()
	for _, q := range []string{
		mixedKeys,
		`{_entities(representations:[{__typename:"World",hello:{name:"A"},foo:"ab"}]){... on World{foo bar}}}`,
		`{_entities(representations:[{__typename:"World",hello:{}}]){__typename}}`,
		`{_entities(representations:[{__typename:"World",hello:null,bar:null}]){__typename}}`,
	} {
		want, got := request(t, m["table"], q), request(t, m["runtime"], q)
		require.Equal(t, want.Errors.Error(), got.Errors.Error(), q)
		require.Equal(t, string(want.Data), string(got.Data), q)
		if q == mixedKeys {
			require.Empty(t, got.Errors)
			require.JSONEq(
				t,
				`{"_entities":[{"__typename":"World","foo":"ab","bar":2,"hello":{"name":"A"}},{"__typename":"World","foo":"foo7","bar":7,"hello":null},{"__typename":"World","foo":"foo3","bar":3,"hello":null},{"__typename":"Hello","greeting":"HELLO BOB"}]}`,
				string(got.Data),
			)
		}
	}
}

func BenchmarkEntityKeys(b *testing.B) {
	m := worldModes()
	for _, mode := range []string{"table", "runtime"} {
		b.Run("mode="+mode, func(b *testing.B) {
			e := m[mode]
			b.ReportAllocs()
			for b.Loop() {
				if resp := request(b, e, mixedKeys); len(resp.Errors) > 0 {
					b.Fatal(resp.Errors)
				}
			}
		})
	}
}

func TestRequires(t *testing.T) {
	m := worldModes()
	for _, rep := range []string{`{__typename:"Planet",name:"p",diameter:12}`, `{__typename:"Planet",name:"p",diameter:"big"}`, `{__typename:"Planet",name:"p"}`} {
		q := "{_entities(representations:[" + rep + "]){...on Planet{name size}}}"
		want, got := request(t, m["table"], q), request(t, m["runtime"], q)
		require.Equal(t, want.Errors.Error(), got.Errors.Error(), q)
		require.Equal(t, string(want.Data), string(got.Data), q)
	}
}

func TestRequiresIsolatesCachedModel(t *testing.T) {
	const sdl = `
 type Query { ping:String }
 type Planet @key(fields:"name") {
  name:String!
  diameter:Int! @external
  size:Int! @requires(fields:"diameter")
 }`
	shared := &model.Planet{Name: "p", Diameter: 99}
	e := executor.New(runtime.MustNewFederatedSchema(
		sdl,
		runtime.Query("ping", func(context.Context, struct{}) (*string, error) { return nil, nil }),
		runtime.Entity(
			"Planet",
			func(context.Context, string) (*model.Planet, error) { return shared, nil },
		),
		runtime.Computed(
			"Planet",
			"size",
			func(_ context.Context, p *model.Planet) (int, error) { return p.Size(), nil },
		),
	))
	resp := request(t, e, `{_entities(representations:[
 {__typename:"Planet",name:"p",diameter:12}
 {__typename:"Planet",name:"p",diameter:4}
 ]){...on Planet{size}}}`)
	require.Empty(t, resp.Errors)
	require.JSONEq(t, `{"_entities":[{"size":120},{"size":40}]}`, string(resp.Data))
	require.Equal(t, 99, shared.Diameter)
}

func TestInvalidEntityKeys(t *testing.T) {
	const sdl = `type Query {ping:String} type World @key(fields:"bar") {bar:Int!}`
	valid := func(context.Context, barKey) (*model.World, error) { return nil, nil }
	wrong := func(context.Context, struct{ Bar string }) (*model.World, error) { return nil, nil }
	for _, tc := range []struct {
		key    runtime.EntityLookup[model.World]
		reason string
	}{
		{runtime.Key("bar", wrong), "runtime: incompatible key field bar"},
		{runtime.Key("missing", valid), "runtime: invalid key field World.missing"},
		{runtime.Key("bar {oops}", valid), "runtime: unsupported key field bar"},
	} {
		require.PanicsWithValue(
			t,
			tc.reason,
			func() { runtime.MustNewFederatedSchema(sdl, runtime.EntityKeys("World", tc.key)) },
		)
	}
}

func TestNestedRequires(t *testing.T) {
	type dimensions struct {
		Width, Height int
		Label         string
	}
	type product struct {
		ID         string
		Dimensions *dimensions
	}
	const sdl = `
 type Query { ping:String }
 type Dimensions { width:Int! height:Int! label:String! }
 type Product @key(fields:"id") {
 id:ID!
 dimensions:Dimensions! @external
 area:Int! @requires(fields:"dimensions { width height }")
 wide:Boolean! @requires(fields:"dimensions { width }")
 }`
	shared := &product{"p", &dimensions{7, 8, "cached"}}
	e := executor.New(runtime.MustNewFederatedSchema(
		sdl,
		runtime.Query("ping", func(context.Context, struct{}) (*string, error) { return nil, nil }),
		runtime.Object[dimensions]("Dimensions"),
		runtime.Entity("Product", func(_ context.Context, id string) (*product, error) {
			if id == "new" {
				return &product{ID: id}, nil
			}
			return shared, nil
		}),
		runtime.Computed(
			"Product",
			"area",
			func(_ context.Context, p *product) (int, error) { return p.Dimensions.Width * p.Dimensions.Height, nil },
		),
		runtime.Computed(
			"Product",
			"wide",
			func(_ context.Context, p *product) (bool, error) { return p.Dimensions.Width > 4, nil },
		),
	))
	resp := request(t, e, `{_entities(representations:[
 {__typename:"Product",id:"p",dimensions:{width:2,height:3}}
 {__typename:"Product",id:"p",dimensions:{width:6,height:4}}
 {__typename:"Product",id:"new",dimensions:{width:1,height:2}}
 ]){...on Product{area wide dimensions{label}}}}`)
	require.Empty(t, resp.Errors)
	require.JSONEq(
		t,
		`{"_entities":[{"area":6,"wide":false,"dimensions":{"label":"cached"}},{"area":24,"wide":true,"dimensions":{"label":"cached"}},{"area":2,"wide":false,"dimensions":{"label":""}}]}`,
		string(resp.Data),
	)
	require.Equal(t, &dimensions{7, 8, "cached"}, shared.Dimensions)
	resp = request(
		t,
		e,
		`{_entities(representations:[{__typename:"Product",id:"p",dimensions:42}]){...on Product{area}}}`,
	)
	require.Contains(t, resp.Errors.Error(), "expected an object for external field dimensions")
}
