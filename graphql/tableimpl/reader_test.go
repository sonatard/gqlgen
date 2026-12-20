package tableimpl

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

func TestLinkedStructReadsBySchemaIndex(t *testing.T) {
	type user struct {
		Name string
		ID   string
	}
	s := NewSchema[*testEC](
		gqlparser.MustLoadSchema(
			&ast.Source{Input: "type User { id: ID!, name: String! } type Query { user: User }"},
		),
	)
	var o Object[*testEC]
	o.InitSparse(s, "User", nil, (**user)(nil), nil)
	s.Link()
	obj := &user{Name: "Alice", ID: "7"}
	read := func(name string) any {
		t.Helper()
		v, err := o.resolver(t.Context(), nil, obj, o.index[name].index, nil)
		require.NoError(t, err)
		return v
	}
	require.Equal(t, "7", read("id"))
	require.Equal(t, "Alice", read("name"))
	obj.Name = "Bob"
	require.Equal(t, "Bob", read("name"))

	// Middleware can change the context and the object before calling next.
	ctx := t.Context()
	next := o.readers[o.index["name"].index].resolver(&ctx, obj)
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	obj.Name = "Carol"
	got, err := next(child)
	require.NoError(t, err)
	require.Equal(t, "Carol", got)
	require.Same(t, child, ctx)
}

func TestLinkedStructRejectsInvalidMapping(t *testing.T) {
	for _, tc := range []struct {
		model  any
		reason string
	}{
		{struct {
			ID string
			Id string
		}{}, "ambiguous"},
		{struct{ id string }{}, "missing"},
	} {
		o := Object[*testEC]{
			Name:   "User",
			fields: []field[*testEC]{{Field: Field[*testEC]{Name: "id"}}},
		}
		typ := reflect.TypeOf(tc.model)
		require.PanicsWithValue(
			t,
			"tableimpl:"+tc.reason+" Go field for User.id in "+typ.String(),
			func() { o.linkStruct(typ) },
		)
	}
}

func TestLinkedReaderPreservesType(t *testing.T) {
	type id string
	type count int64
	type flag bool
	for _, want := range []any{
		true, int(-1), int8(-2), int16(-3), int32(-4), int64(-5),
		uint(1), uint8(2), uint16(3), uint32(4), uint64(5), uintptr(6),
		float32(1.5), float64(2.5), complex64(1 + 2i), complex128(3 + 4i), "Alice",
		id("7"), count(42), flag(true), (*int)(nil),
		[]byte{1},
	} {
		v := reflect.New(reflect.TypeOf(want)).Elem()
		v.Set(reflect.ValueOf(want))
		require.Equal(t, want, linkReader(v.Type())(v))
	}
}
