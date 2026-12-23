//go:build !race && gqlgen_table

package tablemode_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const mergeDirectives = `directive @goField(
  forceResolver: Boolean, name: String, omittable: Boolean, batch: Boolean, type: String
) on INPUT_FIELD_DEFINITION | FIELD_DEFINITION
`

// mergeEdit replaces old with new in the schema.
type mergeEdit struct{ old, new string }

func (e mergeEdit) apply(t *testing.T, schema string) string {
	t.Helper()
	require.Equal(t, 1, strings.Count(schema, e.old), "%q in the schema", e.old)
	return strings.Replace(schema, e.old, e.new, 1)
}

// TestMergedGeneration changes a schema on two branches and merges the code generated for
// each as git does. A merge without conflicts must give the code generated for the merged
// schema: other code may compile and resolve a field in another way, or not at all.
func TestMergedGeneration(t *testing.T) {
	const resolver = ` @goField(forceResolver: true)`
	for _, tc := range []struct {
		name, schema string
		a, b         mergeEdit
	}{
		{
			// A resolver becomes a plain field where every field is a resolver.
			name: "resolver to field and new resolver",
			schema: `type T {
  r1: String @goField(forceResolver: true)
  r2: String @goField(forceResolver: true)
  r3: String @goField(forceResolver: true)
  r4: String @goField(forceResolver: true)
  r5: String @goField(forceResolver: true)
}
`,
			a: mergeEdit{"r1: String" + resolver, "r1: String"},
			b: mergeEdit{
				"r5: String" + resolver,
				"r5: String" + resolver + "\n  c(x: Int!): String" + resolver,
			},
		},
		{
			// The last plain field becomes a resolver.
			name: "field to resolver and new field",
			schema: `type T {
  p: String
  r1: String @goField(forceResolver: true)
  r2: String @goField(forceResolver: true)
  r3: String @goField(forceResolver: true)
  r4: String @goField(forceResolver: true)
}
`,
			a: mergeEdit{"p: String", "p: String" + resolver},
			b: mergeEdit{"r4: String" + resolver, "r4: String" + resolver + "\n  q: String"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := mergeDirectives + "type Query { t: T }\n" + tc.schema
			a, b := tc.a.apply(t, base), tc.b.apply(t, base)
			merged := tc.b.apply(t, a)
			files := mergeGenerated(t, base, a, b)
			for name, want := range generateSchema(t, merged) {
				if got, ok := files[name]; ok {
					require.Equal(t, want, got, name)
				}
			}
		})
	}
}

// generateSchema generates the executor of schema in the follow-schema layout, and returns
// the generated files by name.
func generateSchema(t *testing.T, schema string) map[string]string {
	t.Helper()
	wd, err := os.Getwd()
	require.NoError(t, err)
	defer t.Chdir(wd)
	// The configuration is inside the module, so that the generated package has an import
	// path.
	//nolint:usetesting // see above
	dir, err := os.MkdirTemp(wd, "_merge-")
	require.NoError(t, err)
	defer func() { require.NoError(t, os.RemoveAll(dir)) }()
	configPath := filepath.Join(dir, "gqlgen.yml")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "schema.graphql"), []byte(schema), 0o600))
	require.NoError(t, os.WriteFile(configPath, []byte(`schema: [schema.graphql]
exec:
  layout: follow-schema
  dir: graph
  package: graph
`), 0o600))
	return generate(t, configPath)
}

// mergeGenerated generates the executors of base, a and b, and merges the changes of a and
// b as git does. It returns the files that merge without conflicts.
func mergeGenerated(t *testing.T, base, a, b string) map[string]string {
	t.Helper()
	dir := t.TempDir()
	var versions [3]map[string]string
	for i, schema := range []string{a, base, b} {
		versions[i] = generateSchema(t, schema)
	}
	res := map[string]string{}
	for name := range versions[1] {
		args := []string{"merge-file", "-p"}
		for i, files := range versions {
			path := filepath.Join(dir, []string{"a", "base", "b"}[i])
			require.NoError(t, os.WriteFile(path, []byte(files[name]), 0o600))
			args = append(args, path)
		}
		out, err := exec.CommandContext(t.Context(), "git", args...).Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 128 {
			t.Logf("%s has conflicts:\n%s", name, out)
			continue
		}
		require.NoError(t, err)
		res[name] = string(out)
	}
	return res
}
