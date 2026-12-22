package graphql_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
)

func TestOmittableSetter(t *testing.T) {
	type field = graphql.Omittable[*bool]
	type embedded struct{ *field }
	value := reflect.TypeFor[*bool]()
	for _, typ := range []reflect.Type{nil, reflect.TypeFor[embedded](), reflect.TypeFor[*field](), reflect.TypeFor[graphql.Omittable[*float64]](), value} {
		require.Nil(t, graphql.OmittableSetter(typ, value))
	}
	set := graphql.OmittableSetter(reflect.TypeFor[field](), value)
	require.NotNil(t, set)
	var dst field
	require.False(t, dst.IsSet())
	v := false
	set(&dst, &v)
	require.True(t, dst.IsSet())
	require.Same(t, &v, dst.Value())
	set(&dst, nil)
	require.True(t, dst.IsSet())
	require.Nil(t, dst.Value())
}
