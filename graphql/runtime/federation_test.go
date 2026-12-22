package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/graphql/runtime/internal/federation"
	"github.com/99designs/gqlgen/graphql/runtime/internal/model"
)

type products struct{}

func (products) Entity() federation.EntityResolver  { return products{} }
func (products) Query() federation.QueryResolver    { return products{} }
func (products) Count(context.Context) (int, error) { return 2, nil }
func (products) FindProductByID(_ context.Context, id string) (*model.Product, error) {
	switch id {
	case "missing":
		return nil, nil
	case "fail":
		return nil, errors.New("lookup failed")
	}
	return &model.Product{ID: id, Name: "product " + id}, nil
}

func productModes() map[string]*executor.Executor {
	r := products{}
	es := runtime.MustNewFederatedSchema(federation.SDL,
		runtime.Entity("Product", r.FindProductByID),
		runtime.Query("count", func(ctx context.Context, _ struct{}) (int, error) { return r.Count(ctx) }),
	)
	return map[string]*executor.Executor{
		"table":   executor.New(federation.NewExecutableSchema(federation.Config{Resolvers: r})),
		"runtime": executor.New(es),
	}
}

const entities = `{_entities(representations:[
 {__typename:"Product",id:"2"},{__typename:"Product",id:"missing"},{__typename:"Product",id:"1"}
 ]){__typename ...on Product{id name}}}`

func TestFederation(t *testing.T) {
	for _, tc := range []struct {
		query               string
		introspection, fail bool
	}{
		{entities, false, false},
		{`{_entities(representations:[{__typename:"Product"}]){__typename}}`, false, true},
		{`{_entities(representations:[{__typename:"Product",id:null}]){__typename}}`, false, true},
		{`{_entities(representations:[{id:"1"}]){__typename}}`, false, true},
		{`{count _service{sdl}}`, true, false},
		{`{_service{sdl}}`, false, true},
		{`{_entities(representations:[{__typename:"Product",id:"fail"},{__typename:"Product",id:"1"}]){...on Product{name}}}`, false, true},
		{`{_entities(representations:[{__typename:"Missing"}]){__typename}}`, false, true},
	} {
		m := productModes()
		if tc.introspection {
			for _, e := range m {
				e.Use(extension.Introspection{})
			}
		}
		want, got := request(t, m["table"], tc.query), request(t, m["runtime"], tc.query)
		require.Equal(t, want.Errors.Error(), got.Errors.Error(), tc.query)
		require.Equal(t, tc.fail, len(got.Errors) > 0, tc.query)
		require.Equal(t, string(want.Data), string(got.Data), tc.query)
	}
}
func BenchmarkEntities(b *testing.B) {
	m := productModes()
	for _, mode := range []string{"table", "runtime"} {
		b.Run("mode="+mode, func(b *testing.B) {
			e := m[mode]
			b.ReportAllocs()
			for b.Loop() {
				if resp := request(b, e, entities); len(resp.Errors) > 0 {
					b.Fatal(resp.Errors)
				}
			}
		})
	}
}

func BenchmarkFederationLink(b *testing.B) {
	r := products{}
	entity := runtime.Entity("Product", r.FindProductByID)
	count := runtime.Query("count", func(ctx context.Context, _ struct{}) (int, error) { return r.Count(ctx) })
	b.ReportAllocs()
	for b.Loop() {
		runtime.MustNewFederatedSchema(federation.SDL, entity, count)
	}
}

func TestReferenceOnlyEntity(t *testing.T) {
	const sdl = `type Query { product: Product! }
 type Product @key(fields:"id", resolvable:false){id:ID! name:String!}`
	q := runtime.Query("product", func(context.Context, struct{}) (*model.Product, error) { return &model.Product{ID: "42"}, nil })
	es := runtime.MustNewFederatedSchema(sdl, q, runtime.Object[model.Product]("Product"))
	require.Nil(t, es.Schema().Types["_Entity"])
	require.Nil(t, es.Schema().Query.Fields.ForName("_entities"))
	e := executor.New(es)
	e.Use(extension.Introspection{})
	resp := request(t, e, `{product{id} _service{sdl}}`)
	require.Empty(t, resp.Errors)
	data, err := json.Marshal(map[string]any{"product": map[string]string{"id": "42"}, "_service": map[string]string{"sdl": sdl}})
	require.NoError(t, err)
	require.JSONEq(t, string(data), string(resp.Data))
	require.PanicsWithValue(t, "runtime: invalid entity Product", func() { runtime.MustNewFederatedSchema(sdl, q, runtime.Entity("Product", products{}.FindProductByID)) })
}

func TestMixedResolvableKeys(t *testing.T) {
	const sdl = `type Query { count:Int! }
 type Other @key(fields:"id",resolvable:false){id:ID!}
 type Product @key(fields:"name",resolvable:false){id:ID! name:String!}
 extend type Product @key(fields:"id")`
	es := runtime.MustNewFederatedSchema(sdl,
		runtime.Query("count", func(context.Context, struct{}) (int, error) { return 1, nil }),
		runtime.Entity("Product", products{}.FindProductByID))
	require.Equal(t, []string{"Product"}, es.Schema().Types["_Entity"].Types)
	resp := request(t, executor.New(es), `{_entities(representations:[{__typename:"Product",id:"42"}]){... on Product{name}}}`)
	require.Empty(t, resp.Errors)
	require.JSONEq(t, `{"_entities":[{"name":"product 42"}]}`, string(resp.Data))
}

func TestFederationImports(t *testing.T) {
	const sdl = `extend schema @link(url:"https://specs.apollo.dev/federation/v2.3",import:[
 {name:"@key",as:"@identity"},{name:"@requires",as:"@uses"},{name:"@external",as:"@remote"}
 ])
 type Query { count:Int! }
 type Product { id:ID! name:String! @remote }
 extend type Product @identity(fields:"id"){ title:String! @uses(fields:"name") }`
	es := runtime.MustNewFederatedSchema(sdl,
		runtime.Query("count", func(context.Context, struct{}) (int, error) { return 1, nil }),
		runtime.Entity("Product", products{}.FindProductByID),
		runtime.Computed("Product", "title", func(_ context.Context, p *model.Product) (string, error) { return p.Name, nil }))
	e := executor.New(es)
	e.Use(extension.Introspection{})
	resp := request(t, e, `{_service{sdl} _entities(representations:[{__typename:"Product",id:"1",name:"router"}]){...on Product{title}}}`)
	require.Empty(t, resp.Errors)
	var got struct {
		Service  struct{ SDL string }     `json:"_service"`
		Entities []struct{ Title string } `json:"_entities"`
	}
	require.NoError(t, json.Unmarshal(resp.Data, &got))
	require.Equal(t, sdl, got.Service.SDL)
	require.Len(t, got.Entities, 1)
	require.Equal(t, "router", got.Entities[0].Title)
	for _, alias := range []string{"@key", "@uses", "@", "@1bad", "@__reserved", "bad"} {
		t.Run(alias, func(t *testing.T) {
			bad := strings.Replace(sdl, "@identity", alias, 1)
			want := "runtime: invalid federation alias " + alias
			if alias == "bad" {
				want = "runtime: invalid federation directive import"
			}
			require.PanicsWithValue(t, want, func() { runtime.MustNewFederatedSchema(bad) })
		})
	}
}
