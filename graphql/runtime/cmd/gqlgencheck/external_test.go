package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExternalSchema(t *testing.T) {
	const sdl = `type Query { books(filter: Filter!): [Book!]! }
input Filter { limit: Int! }
type Book { title: String! }`
	path := filepath.Join(t.TempDir(), "catalog schema.graphql")
	checkFile := func(name string, status int, want ...string) {
		t.Helper()
		var output bytes.Buffer
		args := []string{"-schema", path}
		if name != "" {
			args = append(args, "-func", name)
		}
		args = append(args, "./testdata/external")
		got := checkCommand(args, &output)
		require.Equal(t, status, got, output.String())
		for _, msg := range want {
			require.Contains(t, output.String(), msg)
		}
	}
	write := func(s string) {
		t.Helper()
		require.NoError(t, os.WriteFile(path, []byte(s), 0600))
	}
	checkFile("NewSchema", 1, path)
	write("type Query { broken")
	checkFile("NewSchema", 1, path)
	write(sdl)
	checkFile("NewSchema", 0)
	checkFile("Split", 0)
	// Only the external file changes. A cached Go package must still be rechecked.
	write(strings.Replace(sdl, "String!", "Int!", 1))
	checkFile("NewSchema", 1, "catalog.go:", "Book.title (Int!) expects int, got string")
	checkFile("Split", 1, "Book.title (Int!) expects int, got string")
	write(sdl)
	checkFile("NewSchema", 0)
	checkFile("Split", 0)
	checkFile("", 1, "found 5")
	checkFile("Unknown", 1, "found 0")
	checkFile("Missing", 1, "Query.books.filter refers to unregistered GraphQL type Filter", "Query.books returns unregistered OBJECT Book")
	checkFile("Dynamic", 1, "cannot verify all registrations")
	checkFile("Conditional", 1, "cannot verify all registrations")
}
