package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/fieldtypes"
)

func TestFieldTypes(t *testing.T) {
	messages, _ := analyze(t, "fieldtypes")
	const annotation = "incompatible @goField type *github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/fieldtypes.ItemID on Item.id"
	require.Equal(t, []string{"Item.label (String) expects *string, got int", annotation}, messages)
	require.PanicsWithValue(t, "runtime: incompatible field Item.label", fieldtypes.Mismatch)
	require.PanicsWithValue(t, "runtime: "+annotation, fieldtypes.MissingPointer)

	e := executor.New(fieldtypes.Valid())
	run := func(query, want string) {
		t.Helper()
		ctx := graphql.StartOperationTrace(t.Context())
		oc, errs := e.CreateOperationContext(ctx, &graphql.RawParams{Query: query})
		require.Empty(t, errs)
		next, ctx := e.DispatchOperation(ctx, oc)
		got := next(ctx)
		require.Empty(t, got.Errors)
		require.JSONEq(t, want, string(got.Data))
	}
	const fields = "{id parentID owner color label count at note computed}"
	run(
		`{item(id:"q",input:{id:"1",parentID:"2",owner:"3",color:RED,label:"l",count:4,at:"2026-01-02T03:04:05Z",detail:{note:"n"},extra:{note:"x"},details:[{note:"d"}]})`+fields+`}`,
		`{"item":{"id":"item-1","parentID":"item-2","owner":"3","color":"RED","label":"l","count":4,"at":"2026-01-02T03:04:05Z","note":"q n x 1","computed":"3"}}`,
	)
	run(
		`{item(id:"q",input:{id:"1",parentID:null,color:null,count:4,at:"2026-01-02T03:04:05Z",detail:{note:"n"},details:[]})`+fields+`}`,
		`{"item":{"id":"item-1","parentID":null,"owner":"","color":null,"label":"","count":4,"at":"2026-01-02T03:04:05Z","note":"q n  0","computed":""}}`,
	)
	run(`{first(color:BLUE)}`, `{"first":"item-BLUE"}`)
}
