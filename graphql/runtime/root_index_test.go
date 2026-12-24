package runtime_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql/runtime"
)

func wideRoots(n int) (*ast.Schema, []runtime.Binding) {
	var fields strings.Builder
	var bindings []runtime.Binding
	for i := range n {
		fmt.Fprintf(&fields, "f%d: Int! ", i)
		name := fmt.Sprintf("f%d", n-i-1)
		fn := func(context.Context, struct{}) (int, error) { return i, nil }
		bindings = append(bindings, runtime.Query(name, fn), runtime.Mutation(name, fn))
	}
	return gqlparser.MustLoadSchema(
		&ast.Source{
			Input: fmt.Sprintf("type Query {%[1]s} type Mutation {%[1]s}", fields.String()),
		},
	), bindings
}

func TestWideRoots(t *testing.T) {
	s, b := wideRoots(16)
	runtime.MustLinkSchema(s, b...)
	require.PanicsWithValue(
		t,
		"runtime: duplicate resolver f15",
		func() { runtime.MustLinkSchema(s, append(b, b[0])...) },
	)
	require.PanicsWithValue(
		t,
		"runtime: missing resolver Query.f15",
		func() { runtime.MustLinkSchema(s, b[1:]...) },
	)
	require.PanicsWithValue(
		t,
		"runtime: missing resolver Mutation.f0",
		func() { runtime.MustLinkSchema(s, b[:len(b)-1]...) },
	)
	runtime.MustLinkSchema(s, b...)
}

func BenchmarkWideRootLink(b *testing.B) {
	s, bindings := wideRoots(400)
	b.ReportAllocs()
	for b.Loop() {
		runtime.MustLinkSchema(s, bindings...)
	}
}
