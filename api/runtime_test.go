package api

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/codegen/config"
)

func TestRuntimeGeneration(t *testing.T) {
	for _, dir := range []string{"default", "workerlimit", "batchresolver_followschema", "batchresolver_valueslices"} {
		t.Run(dir, func(t *testing.T) {
			t.Chdir(filepath.Join("testdata", dir))
			t.Cleanup(func() { cleanup(".") })
			load := func() *config.Config {
				cfg, err := config.LoadConfigFromDefaultLocations()
				require.NoError(t, err)
				cfg.SkipModTidy = true
				cfg.SkipValidation = false
				return cfg
			}
			read := func(path string) string { b, err := os.ReadFile(path); require.NoError(t, err); return string(b) }
			cfg := load()
			require.NoError(t, Generate(cfg))
			path := cfg.Exec.Filename
			if cfg.Exec.Layout == config.ExecLayoutFollowSchema {
				path = "graph/root_.generated.go"
			}
			models := read(cfg.Model.Filename)
			const resolverPath = "graph/schema.resolvers.go"
			resolver := read(resolverPath)
			// Compare each rewrite against resolvergen with the same starting file.
			var expected []string
			for range 2 {
				require.NoError(t, Generate(load()))
				expected = append(expected, read(resolverPath))
			}
			require.NoError(t, os.WriteFile(resolverPath, []byte(resolver), 0o600))
			original := read(path)
			cfg = load()
			cfg.Exec.Mode = "runtime"
			cfg.AutobindGetterHaser = true
			require.ErrorContains(t, Generate(cfg), "autobind_getter_haser")
			require.Equal(t, original, read(path))
			for i := range 2 {
				cfg = load()
				cfg.Exec.Mode = "runtime"
				require.NoError(t, GenerateIncremental(cfg, []string{"unknown.graphqls"}, false))
				got := read(path)
				require.Contains(t, got, "runtime.MustLinkSchema")
				require.NotContains(t, got, "type executionContext")
				if dir == "workerlimit" {
					require.Contains(t, got, "runtime.WorkerLimit(1)")
				}
				require.Equal(t, models, read(cfg.Model.Filename))
				require.Equal(t, expected[i], read(resolverPath))
				if i == 1 {
					require.Equal(t, original, got)
				}
				original = got
			}
			if cfg.Exec.Layout == config.ExecLayoutFollowSchema {
				require.Contains(t, read("graph/b_cat.generated.go"), "type Cat implements Animal")
				require.NotContains(t, original, "type Cat implements Animal")
				const userFile = "graph/user.generated.go"
				const userCode = "package graph\n// generated!.gotpl ***\n"
				require.NoError(t, os.WriteFile(userFile, []byte(userCode), 0o600))
				cfg = load()
				cfg.Exec = config.ExecConfig{
					Mode:     "runtime",
					Layout:   config.ExecLayoutSingleFile,
					Filename: filepath.Join(cfg.Exec.Dir(), "generated.go"),
					Package:  "graph",
				}
				require.NoError(t, Generate(cfg))
				require.NoFileExists(t, path)
				require.NoFileExists(t, "graph/b_cat.generated.go")
				require.Equal(t, userCode, read(userFile))
			}
		})
	}
}

func TestRuntimeOptions(t *testing.T) {
	t.Chdir("testdata/default")
	t.Cleanup(func() { cleanup(".") })
	cfg, err := config.LoadConfigFromDefaultLocations()
	require.NoError(t, err)
	cfg.Exec.Mode = "runtime"
	cfg.SkipModTidy = true
	cfg.OmitComplexity = true
	cfg.OmitPanicHandler = true
	cfg.CallArgumentDirectivesWithNull = true
	cfg.StructTag = "gqlgen"
	cfg.Sources[0].Input += "\ndirective @publish on FIELD_DEFINITION\n"
	cfg.Directives["publish"] = config.DirectiveConfig{SkipRuntime: true}
	cfg.Models["Todo"] = config.TypeMapEntry{
		Fields: map[string]config.TypeMapField{"text": {FieldName: "Title"}},
	}
	require.NoError(t, Generate(cfg))
	b, err := os.ReadFile(cfg.Exec.Filename)
	require.NoError(t, err)
	for _, want := range []string{
		`runtime.SkipDirective("publish")`,
		`runtime.FieldName("Todo", "text", "Title")`,
		`runtime.StructTag("gqlgen")`,
		"runtime.OmitPanicHandler()",
		"runtime.CallArgumentDirectivesWithNull()",
	} {
		require.Contains(t, string(b), want)
	}
	require.NotContains(t, string(b), "runtime.Complexity(")
	// Split the same schema, including the exceptional bindings, across files.
	cfg, err = config.LoadConfigFromDefaultLocations()
	require.NoError(t, err)
	cfg.SkipModTidy = true
	cfg.Exec = config.ExecConfig{
		Mode: "runtime", Layout: config.ExecLayoutFollowSchema,
		DirName: "graph", Package: "graph",
	}
	cfg.Sources[0].Input += "\ndirective @publish on FIELD_DEFINITION\n"
	cfg.Directives["publish"] = config.DirectiveConfig{SkipRuntime: true}
	require.NoError(t, Generate(cfg))
	require.NoFileExists(t, "graph/generated.go")
	b, err = os.ReadFile("graph/schema.generated.go")
	require.NoError(t, err)
	require.Contains(t, string(b), `runtime.SkipDirective("publish")`)
}

func TestRuntimeRejectsFederation(t *testing.T) {
	t.Chdir("testdata/federation2")
	cfg, err := config.LoadConfigFromDefaultLocations()
	require.NoError(t, err)
	cfg.Exec.Mode = "runtime"
	require.ErrorContains(t, Generate(cfg), "federation")
}
