package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/typedfields"
)

func TestTypedFields(t *testing.T) {
	const mismatch = "incompatible @goField type other.ID on Record.id"
	messages, _ := analyze(t, "typedfields")
	require.Equal(t, []string{mismatch, "missing directive @guard used on Query"}, messages)
	require.PanicsWithValue(t, "runtime: "+mismatch, typedfields.Invalid)
	require.PanicsWithValue(
		t,
		"runtime: missing type directive @guard on Query",
		typedfields.MissingGuard,
	)
	e := executor.New(typedfields.Valid())
	ctx := graphql.StartOperationTrace(t.Context())
	oc, errs := e.CreateOperationContext(
		ctx,
		&graphql.RawParams{Query: `{record(filter:{id:"1"}){id}}`},
	)
	require.Empty(t, errs)
	next, ctx := e.DispatchOperation(ctx, oc)
	got := next(ctx)
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"record":{"id":"out-in-1"}}`, string(got.Data))
}
