package tableimpl

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

func newExtendSchema() *Schema[*testEC] {
	s := NewSchema[*testEC](gqlparser.MustLoadSchema(
		&ast.Source{Name: "a.graphql", Input: `type Query { a: String! }`},
		&ast.Source{Name: "b.graphql", Input: `extend type Query { b1: String! b2: String! }`},
	))
	s.RegisterOut("String!", s.Scalars.String.NonNull.Out)
	return s
}

func resolvePart(names ...string) Resolve[*testEC] {
	return func(_ context.Context, _ *testEC, _ any, field int, _ map[string]any) (any, error) {
		return names[field], nil
	}
}

// Each part resolves its fields by their index in the part, in whatever order the parts
// and their fields are, while the index of the field stays that of the object.
func TestExtendObject(t *testing.T) {
	s := newExtendSchema()
	var query Object[*testEC]
	query.InitSparseResolvers(s, "Query", nil, nil, nil)
	s.ExtendObject("Query", resolvePart("b2", "b1"), []string{"b2", "b1"}, nil)
	s.ExtendObject("Query", resolvePart("a"), []string{"a"}, []Field[*testEC]{
		{Name: "a", IsMethod: true},
	})
	s.Link()

	for i, name := range []string{"a", "b1", "b2"} {
		f := query.index[name]
		require.Equal(t, i, f.index)
		res, err := f.resolver(t.Context(), nil, nil, f.resolveIndex, nil)
		require.NoError(t, err)
		require.Equal(t, name, res)
	}
	require.True(t, query.index["a"].IsMethod)
	require.True(t, query.index["a"].IsResolver)
}

func TestExtendObjectMismatch(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		init       func(s *Schema[*testEC], query *Object[*testEC])
	}{
		{
			"missing part", "tableimpl:no Resolve for Query.b1\ntableimpl:no Resolve for Query.b2",
			func(s *Schema[*testEC], query *Object[*testEC]) {
				query.InitSparseResolvers(s, "Query", nil, nil, nil)
				s.ExtendObject("Query", resolvePart("a"), []string{"a"}, nil)
			},
		},
		{
			"unknown field", "tableimpl:type Query has no field gone",
			func(s *Schema[*testEC], query *Object[*testEC]) {
				query.InitSparseResolvers(s, "Query", nil, nil, nil)
				s.ExtendObject("Query", resolvePart("a"), []string{"a", "b1", "b2", "gone"}, nil)
			},
		},
		{
			"unknown object", `tableimpl:ExtendObject of unknown object "Gone"`,
			func(s *Schema[*testEC], query *Object[*testEC]) {
				query.InitSparseResolvers(s, "Query", resolvePart("a", "b1", "b2"), nil, nil)
				s.ExtendObject("Gone", resolvePart("a"), []string{"a"}, nil)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newExtendSchema()
			var query Object[*testEC]
			tc.init(s, &query)
			require.PanicsWithError(t, tc.want, s.Link)
		})
	}
}
