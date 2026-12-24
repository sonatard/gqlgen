package federation

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/client"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	computedrequiresResolvers "github.com/99designs/gqlgen/plugin/federation/testdata/computedrequires"
	computedrequires "github.com/99designs/gqlgen/plugin/federation/testdata/computedrequires/generated"
	planetmodel "github.com/99designs/gqlgen/plugin/federation/testdata/computedrequires/generated/models"
)

type nestedRoot struct {
	computedrequiresResolvers.Resolver
}

func (r *nestedRoot) MultiHello() computedrequires.MultiHelloResolver { return r }

// Drop the middle result. The child batch must receive parents a and c,
// with the first and third representations (sizes 1 and 3).
func (*nestedRoot) Planet(
	_ context.Context,
	parents []*planetmodel.MultiHello,
) ([]*planetmodel.MultiPlanetRequiresNested, error) {
	out := make([]*planetmodel.MultiPlanetRequiresNested, len(parents))
	for i, p := range parents {
		if i != 1 {
			out[i] = &planetmodel.MultiPlanetRequiresNested{Name: p.Name}
		}
	}
	return out, nil
}

func (r *nestedRoot) MultiPlanetRequiresNested() computedrequires.MultiPlanetRequiresNestedResolver {
	return r
}

func (r *nestedRoot) Sizes(
	ctx context.Context,
	obj *planetmodel.MultiPlanetRequiresNested,
	rep map[string]any,
) ([]int, error) {
	return r.Resolver.MultiPlanetRequiresNested().Sizes(ctx, obj, rep)
}

func (r *nestedRoot) Size(
	ctx context.Context,
	parents []*planetmodel.MultiPlanetRequiresNested,
	reps []map[string]any,
) ([]int, error) {
	if len(parents) != 2 || len(reps) != 2 || parents[0].Name != "a - from multiget" ||
		parents[1].Name != "c - from multiget" ||
		reps[0]["name"] != "a" ||
		reps[1]["name"] != "c" {
		return nil, fmt.Errorf(
			"unexpected batch of %d parents with representations %v",
			len(parents),
			reps,
		)
	}
	return r.Resolver.MultiPlanetRequiresNested().Size(ctx, parents, reps)
}

// Functions assumes a fixed depth for @requires and fails below a batch result.
func TestNestedBatch(t *testing.T) {
	s := computedrequires.NewExecutableSchema(computedrequires.Config{Resolvers: &nestedRoot{}})
	srv := handler.New(s)
	srv.AddTransport(transport.POST{})
	resp, err := client.New(srv).RawPost(`{_entities(representations:[
   {__typename:"MultiHello",name:"a",world:{foo:"a"}},
   {__typename:"MultiHello",name:"b",world:{foo:"bb"}},
   {__typename:"MultiHello",name:"c",world:{foo:"ccc"}}
 ]){... on MultiHello {planet{name size}}}}`)
	require.NoError(t, err)
	require.Empty(t, resp.Errors)
	require.Equal(t, map[string]any{"_entities": []any{
		map[string]any{"planet": map[string]any{"name": "a - from multiget", "size": float64(1)}},
		map[string]any{"planet": nil},
		map[string]any{"planet": map[string]any{"name": "c - from multiget", "size": float64(3)}},
	}}, resp.Data)
}
