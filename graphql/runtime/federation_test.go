package runtime_test

import (
	"context"
	"errors"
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
