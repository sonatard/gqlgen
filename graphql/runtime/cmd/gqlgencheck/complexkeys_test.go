package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/complexkeys"
)

func TestComplexFederation(t *testing.T) {
	cases := []struct {
		call    func()
		message string
	}{
		{complexkeys.Duplicate, "duplicate entity lookup on Product"},
		{complexkeys.Missing, "expected one lookup per key on Product"},
		{complexkeys.WrongLeaf, "incompatible key field shop.id"},
		{complexkeys.WrongPath, "invalid key field Shop.absent"},
		{complexkeys.NilLookup, "invalid key arguments for sku"},
		{complexkeys.MissingBatchKey, "missing representation key for User"},
		{complexkeys.PrivateKey, "invalid representation User.id"},
		{complexkeys.WrongBatchType, "invalid representation User.ID"},
		{complexkeys.InvalidInterface, "expected ID key on Node"},
		{complexkeys.InvalidRequirement, "expected an external field for User.name"},
	}
	messages, _ := analyze(t, "complexkeys")
	require.Len(t, messages, len(cases), messages)
	for i, tc := range cases {
		require.Equal(t, tc.message, messages[i])
		require.PanicsWithValue(t, "runtime: "+tc.message, tc.call)
	}
	require.NotPanics(t, complexkeys.Valid)
	require.NotPanics(t, complexkeys.ValidBatch)
}

func TestImportedEntityKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shop.graphql")
	var out bytes.Buffer
	require.NoError(t, os.WriteFile(path, []byte(complexkeys.Schema), 0600))
	require.NoError(t, checkExternal(path, "./testdata/complexkeys", "Valid", &out), out.String())
	changed := strings.Replace(complexkeys.Schema, "sku: Int!", "sku: String!", 1)
	require.NoError(t, os.WriteFile(path, []byte(changed), 0600))
	require.Error(t, checkExternal(path, "./testdata/complexkeys", "Valid", &out))
	require.Contains(t, out.String(), "incompatible key field sku")
}
