package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/scalarchecks"
)

func TestScalarFuncChecks(t *testing.T) {
	messages, _ := analyze(t, "scalarchecks")
	require.Equal(
		t,
		[]string{
			"missing resolver for Query.echo",
			"incompatible scalar Int",
			"invalid scalar Blob",
			"invalid scalar Blob",
		},
		messages,
	)
	require.NotPanics(t, scalarchecks.Valid)
	require.NotPanics(t, scalarchecks.ValidMap)
	require.NotPanics(t, scalarchecks.ValidMapInput)
	require.PanicsWithValue(t, "runtime: missing resolver Query.echo", scalarchecks.Missing)
	require.PanicsWithValue(t, "runtime: incompatible scalar Int", scalarchecks.InvalidBuiltin)
	require.PanicsWithValue(t, "runtime: invalid scalar Blob", scalarchecks.InvalidPointer)
	require.PanicsWithValue(t, "runtime: invalid scalar Blob", scalarchecks.NilCodec)
}
