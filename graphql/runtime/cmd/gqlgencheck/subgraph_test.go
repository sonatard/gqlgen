package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/subgraphchecks"
)

func TestSubgraphChecks(t *testing.T) {
	messages, _ := analyze(t, "subgraphchecks")
	require.Equal(
		t,
		[]string{
			"invalid entity Product",
			"unsupported key for Product",
			"missing resolver for Query.count",
		},
		messages,
	)
	require.NotPanics(t, subgraphchecks.Valid)
	require.PanicsWithValue(t, "runtime: invalid entity Product", subgraphchecks.ReferenceOnly)
	require.PanicsWithValue(t, "runtime: unsupported key for Product", subgraphchecks.WrongKey)
	require.PanicsWithValue(t, "runtime: missing resolver Query.count", subgraphchecks.MissingRoot)
	path := filepath.Join(t.TempDir(), "schema.graphql")
	var out bytes.Buffer
	require.NoError(
		t,
		os.WriteFile(
			path,
			[]byte(strings.Replace(subgraphchecks.ValidSDL, "ID!", "Int!", 1)),
			0o600,
		),
	)
	require.Error(t, checkExternal([]string{path}, "./testdata/subgraphchecks", "Valid", &out))
	require.Contains(t, out.String(), "unsupported key for Product")
}
