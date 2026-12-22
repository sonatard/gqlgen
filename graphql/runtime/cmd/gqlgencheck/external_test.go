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
		require.NoError(t, os.WriteFile(path, []byte(s), 0o600))
	}
	checkFile("NewSchema", 1, path)
	write("type Query { broken")
	checkFile("NewSchema", 1, path)
	write(sdl)
	const directive = "directive @goField(batch: Boolean) on FIELD_DEFINITION\n"
	write(directive + strings.Replace(sdl, "String!", "String! @goField(batch:true)", 1))
	checkFile("NewSchema", 1, "Book.title requires Batch")
	write(directive + strings.Replace(sdl, "String!", "String! @goField(batch:false)", 1))
	checkFile("NewSchema", 0)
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
	checkFile("", 1, "found 6")
	checkFile("Unknown", 1, "found 0")
	checkFile(
		"Missing",
		1,
		"Query.books.filter refers to unregistered GraphQL type Filter",
		"Query.books returns unregistered OBJECT Book",
	)
	checkFile("Dynamic", 1, "cannot verify all registrations")
	checkFile("DynamicConcat", 1, "cannot verify all registrations")
	checkFile("Conditional", 1, "cannot verify all registrations")
}

func TestImportedGroups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.graphql")
	const sdl = "type Query { featured: Book books(filter: Filter!): [Book!]! } input Filter { limit: Int! } type Book { title: String! }"
	for _, tc := range []struct{ schema, want string }{
		{sdl, ""},
		{strings.Replace(sdl, "String!", "Int!", 1), "Book.title (Int!) expects int, got string"},
		{strings.Replace(sdl, "limit: Int!", "limit: String!", 1), "Filter.limit (String!) expects string, got int"},
		{sdl + " extend type Query { missing: Int! }", "missing resolver for Query.missing"},
	} {
		require.NoError(t, os.WriteFile(path, []byte(tc.schema), 0o600))
		var out bytes.Buffer
		err := checkExternal([]string{path}, "./testdata/cross", "New", &out)
		if tc.want == "" {
			require.NoError(t, err, out.String())
			continue
		}
		require.Error(t, err)
		require.Contains(t, out.String(), tc.want)
	}
	// A method with the same name as a static package helper is still dynamic.
	var output bytes.Buffer
	require.Error(t, checkExternal([]string{path}, "./testdata/cross", "Dynamic", &output))
	require.Contains(t, output.String(), "cannot verify all registrations")
}

func TestExternalSchemaExtensions(t *testing.T) {
	dir := t.TempDir()
	base, ext := filepath.Join(dir, "base.graphql"), filepath.Join(dir, "extension.graphql")
	require.NoError(
		t,
		os.WriteFile(base, []byte("type Query\ninput Filter { limit: Int! }"), 0o600),
	)
	args := []string{"-schema", base, "-schema", ext, "-func", "NewSchema", "./testdata/external"}
	for _, tc := range []struct {
		sdl    string
		status int
		want   string
	}{
		{"extend type Query { books(filter: Filter!): [Book!]! } type Book { title: String! }", 0, ""},
		{"extend type Query { books(filter: Filter!): [Book!]! } type Book { title: Int! }", 1, "Book.title"},
		{"extend type Query {", 1, ext},
	} {
		require.NoError(t, os.WriteFile(ext, []byte(tc.sdl), 0o600))
		var out bytes.Buffer
		require.Equal(t, tc.status, checkCommand(args, &out), out.String())
		require.Contains(t, out.String(), tc.want)
	}
}
