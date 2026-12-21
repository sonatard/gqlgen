package main

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Exercise serialization and fact propagation through the actual vet driver.
// The invalid package must fail even when its dependency is cached.
func TestVetImportedGroups(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a vet tool")
	}
	tool := filepath.Join(t.TempDir(), "gqlgencheck.exe")
	run := func(args ...string) (string, error) {
		out, err := exec.CommandContext(t.Context(), "go", args...).CombinedOutput()
		return string(out), err
	}
	out, err := run("build", "-o", tool, ".")
	require.NoError(t, err, out)
	out, err = run("vet", "-vettool="+tool, "./testdata/cross")
	require.NoError(t, err, out)
	out, err = run("vet", "-vettool="+tool, "./testdata/cross/bad")
	require.Error(t, err)
	require.Contains(t, out, "Book.title (Int!) expects int, got string")
}
