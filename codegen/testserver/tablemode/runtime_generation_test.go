//go:build !race

package tablemode_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/api"
	"github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/internal/guard"
	"github.com/99designs/gqlgen/plugin"
)

// Rebuild the table side of TestOtherSchemas with the runtime adapter. An
// overlay keeps the original resolvers and avoids committing twelve copies.
func TestRuntimeOtherSchemas(t *testing.T) {
	root, err := os.Getwd()
	require.NoError(t, err)
	replacements := map[string]string{}
	for _, name := range []string{
		"noquery", "querytype", "caseargs", "aliases", "linked", "introspected", "rebound",
		"listbench", "withnull", "batchglobal", "batchvalues", "batchfs", "federation",
	} {
		path := filepath.Join(root, name, "table")
		opts := []api.Option{func(c *config.Config, _ *[]plugin.Plugin) { c.Exec.Mode = "runtime" }}
		if name == "linked" {
			opts = append(opts, api.AddPlugin(guard.Plugin{}))
		}
		dir, err := generateWith(t, filepath.Join(path, "gqlgen.yml"), opts...)
		if name == "federation" {
			require.ErrorContains(t, err, "federation")
			continue
		}
		require.NoError(t, err, name)
		files, err := os.ReadDir(dir)
		require.NoError(t, err)
		for _, file := range files {
			if file.Name() != "models-gen.go" {
				replacements[filepath.Join(path, file.Name())] = filepath.Join(dir, file.Name())
			}
		}
	}
	overlay := filepath.Join(t.TempDir(), "overlay.json")
	data, err := json.Marshal(map[string]map[string]string{"Replace": replacements})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(overlay, data, 0o600))
	// Federation has nine requests and is rejected above before generation.
	cmd := exec.CommandContext(t.Context(), "go", "test", "-overlay", overlay,
		"-count=1", "-v", "-run", "^TestOtherSchemas$",
		"-skip", "^TestOtherSchemas$/^federation$", ".")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	require.Equal(t, 25, strings.Count(string(out), "/runtime ("))
}
