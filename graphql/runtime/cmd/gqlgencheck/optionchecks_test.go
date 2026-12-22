package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/optionchecks"
)

func TestOptionBindings(t *testing.T) {
	messages, _ := analyze(t, "optionchecks")
	require.Equal(t, []string{
		"Item.label has no matching exported Go field",
		"Item.label (String!) expects string, got int",
		"FieldName requires a stored field Item.label",
		"invalid field name for Item.absent",
		"cannot skip directive @goField",
	}, messages)
	// Every registration that the analyzer rejects also fails at startup.
	for _, invalid := range []func(){
		optionchecks.WrongName, optionchecks.WrongType, optionchecks.Unused,
		optionchecks.UnknownField, optionchecks.SkippedLink,
	} {
		require.Panics(t, invalid)
	}
	e := executor.New(optionchecks.Valid())
	ctx := graphql.StartOperationTrace(t.Context())
	oc, errs := e.CreateOperationContext(
		ctx,
		&graphql.RawParams{
			Query: `{item(filter:{owner_id:"1",label:"a"},dry_run:true){id created_at label kind}}`,
		},
	)
	require.Empty(t, errs)
	next, ctx := e.DispatchOperation(ctx, oc)
	got := next(ctx)
	require.Empty(t, got.Errors)
	require.JSONEq(
		t,
		`{"item":{"id":"1","created_at":"now","label":"a","kind":"k"}}`,
		string(got.Data),
	)
}
