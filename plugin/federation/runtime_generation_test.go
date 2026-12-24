package federation_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/api"
	"github.com/99designs/gqlgen/codegen/config"
)

// Keep import paths (including autobind and custom models) unchanged. Generate
// in a private module so the same tests can exercise both executors.
func TestGeneratedRuntime(t *testing.T) {
	// api.TestRuntimeGeneration still checks CRLF regeneration on Windows.
	if runtime.GOOS == "windows" {
		t.Skip("generating and testing federation fixtures exceeds the Windows CI job time budget")
	}
	if testing.CoverMode() != "" {
		t.Skip("subprocess tests add little coverage and time out CI")
	}
	root := t.TempDir()
	copyFixtureModule(t, root)
	t.Chdir(filepath.Join(root, "plugin", "federation"))
	copyTest := func(name string) {
		data, err := os.ReadFile("testdata/" + name)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(name, data, 0o600))
	}
	copyTest("runtime_test.go")
	paths, err := filepath.Glob("testdata/*/*.yml")
	require.NoError(t, err)
	require.Len(t, paths, 24)
	run := func(mode string) {
		args := []string{"test", "-count=1", "-p=2"}
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range info.Settings {
				if setting.Key == "-race" && setting.Value == "true" {
					args = append(args, "-race")
				}
			}
		}
		// Existing tests rewrite fixtures, so run them last.
		if mode == "batch" {
			args = append(args, "-skip", "^(TestGeneratedRuntime|TestFederationResponses)$")
		} else {
			args = append(args, "-run", "^TestFederationResponses$")
		}
		cmd := exec.CommandContext(t.Context(), "go", append(args, ".")...)
		cmd.Env = append(os.Environ(), "FEDERATION_MODE="+mode)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	for _, mode := range []string{"functions", "runtime"} {
		for _, path := range paths {
			// Negative fixtures for invalid keys and invalid interface extensions.
			if path == filepath.FromSlash("testdata/keyfieldundeclared/keyfieldundeclared.yml") ||
				path == filepath.FromSlash("testdata/interfaces/extends.yml") {
				continue
			}
			t.Run(mode+"/"+filepath.ToSlash(path), func(t *testing.T) {
				cfg, err := config.LoadConfig(path)
				require.NoError(t, err)
				dir := filepath.Dir(path)
				// Both interface schemas and the default model filenames collide.
				if filepath.Base(dir) == "interfaces" {
					dir = strings.TrimSuffix(path, ".yml")
					cfg.Exec.Filename = filepath.Join(dir, "generated", "exec.go")
					cfg.Federation.Filename = filepath.Join(dir, "generated", "federation.go")
				}
				if filepath.Base(cfg.Model.Filename) == "models_gen.go" {
					cfg.Model.Filename = filepath.Join(dir, "generated", "models_gen.go")
				}
				if mode == "functions" {
					if _, err := os.Stat(cfg.Exec.Filename); err == nil {
						return
					}
				} else {
					cfg.Exec.Mode = "runtime"
				}
				cfg.SkipModTidy = true
				cfg.SkipValidation = true
				require.NoError(t, api.Generate(cfg))
			})
		}
		run(mode)
	}
	const schema = "testdata/computedrequires/schema.graphql"
	const extra = "\nextend type MultiHello { planet: MultiPlanetRequiresNested @goField(batch: true) }\n"
	data, err := os.ReadFile(schema)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(schema, append(data, extra...), 0o600))
	cfg, err := config.LoadConfig("testdata/computedrequires/gqlgen.yml")
	require.NoError(t, err)
	cfg.Exec.Mode = "runtime"
	cfg.SkipModTidy, cfg.SkipValidation = true, true
	require.NoError(t, api.Generate(cfg))
	copyTest("batch_test.go")
	run("batch")
}

// Other packages regenerate their own fixtures while go test ./... runs.
// Copy only their sources and templates, and the complete federation package.
func copyFixtureModule(t *testing.T, root string) {
	t.Helper()
	src := os.DirFS("../..")
	for _, name := range []string{"go.mod", "go.sum", "api", "client", "codegen", "complexity", "graphql", "internal", "plugin"} {
		err := fs.WalkDir(src, name, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			dest := filepath.Join(root, filepath.FromSlash(path))
			if d.IsDir() {
				if path == "plugin/federation" {
					if err := os.CopyFS(dest, os.DirFS("../../plugin/federation")); err != nil {
						return err
					}
					return fs.SkipDir
				}
				if d.Name() == "testdata" || path == "codegen/testserver" {
					return fs.SkipDir
				}
				return os.MkdirAll(dest, 0o700)
			}
			if strings.HasSuffix(path, "_test.go") {
				return nil
			}
			data, err := fs.ReadFile(src, path)
			if err != nil {
				return err
			}
			return os.WriteFile(dest, data, 0o600)
		})
		require.NoError(t, err)
	}
}
