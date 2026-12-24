package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/listchecks"
)

func TestNestedListChecks(t *testing.T) {
	messages, _ := analyze(t, "listchecks")
	require.Len(t, messages, 3)
	require.Contains(t, messages[0], "Query.echo.rows ([[[Int]]]) expects [][][]*int, got [][]*int")
	require.Contains(
		t,
		messages[1],
		"Query.echo result ([[[Int]]]) expects [][][]*int, got [][][]int",
	)
	require.Contains(t, messages[2], "invalid GraphQL schema")
	require.NotPanics(t, listchecks.Valid)
	require.PanicsWithValue(t, "runtime: invalid argument echo.rows", listchecks.WrongDepth)
	require.PanicsWithValue(
		t,
		"runtime: invalid result for Query.echo",
		listchecks.WrongNullability,
	)
	require.Panics(t, listchecks.InvalidSDL)
}
