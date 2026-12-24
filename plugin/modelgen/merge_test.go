//go:build !race

// The race detector only slows these tests down, so test-table.yaml runs them without it.

package modelgen

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/sync/errgroup"

	"github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/internal/code"
)

// mergeSchema has every kind of type, with and without descriptions. The names of the types
// are not in the order of the schema.
var mergeSchema = map[string]string{
	"query.graphql": `type Query {
  t: T
}
`,
	"z.graphql": `type T implements Node {
  id: ID!
  a: String
  other: Int
}
"""A type with descriptions"""
type S {
  """The first field"""
  a: String
  """The second field"""
  other: Int
}
interface Node {
  id: ID!
}
interface Unused {
  a: String
  other: Int
}
union Either = S | T
union Other = S | T
input In {
  a: String
  other: Int
}
`,
	"a.graphql": `enum Kind {
  A
  OTHER
  C
}
enum Described {
  """The first value"""
  A
  """The second value"""
  OTHER
}
type Last {
  a: String
}
`,
}

// mergeChange is a change that a branch makes to mergeSchema.
type mergeChange struct {
	name  string
	files map[string]string
}

// mergeChanges returns a change for every place of mergeSchema: a field, a value or a type
// added there, and the field or value there removed.
func mergeChanges() []mergeChange {
	var res []mergeChange
	for _, file := range slices.Sorted(maps.Keys(mergeSchema)) {
		lines := strings.Split(strings.TrimSuffix(mergeSchema[file], "\n"), "\n")
		var kind, name string
		for i := 0; i <= len(lines); i++ {
			// change replaces the first remove lines from line i with add.
			change := func(what string, remove int, add string) {
				files := maps.Clone(mergeSchema)
				changed := slices.Concat(lines[:i], strings.Split(add, "\n"), lines[i+remove:])
				if add == "" {
					changed = slices.Concat(lines[:i], lines[i+remove:])
				}
				files[file] = strings.Join(changed, "\n") + "\n"
				res = append(res, mergeChange{fmt.Sprintf("%s:%d: %s", file, i+1, what), files})
			}
			if i > 0 && strings.HasSuffix(lines[i-1], `"""`) {
				continue // between a description and what it describes
			}
			if i == len(lines) || !strings.HasPrefix(lines[i], " ") && lines[i] != "}" {
				suffix := strings.TrimSuffix(file, ".graphql")
				change("new type", 0, fmt.Sprintf("type New%d%s {\n  id: String\n}", i, suffix))
				change("new enum", 0, fmt.Sprintf("enum New%d%s {\n  X\n}", i, suffix))
				if i < len(lines) {
					if words := strings.Fields(lines[i]); strings.HasSuffix(lines[i], "{") {
						kind, name = words[0], words[1]
					}
				}
				continue
			}
			if name == "Node" || name == "Query" {
				continue // T implements Node; Query has no fields in Go
			}
			// The long names make gofmt align the neighbors, where nothing prevents it.
			if kind == "enum" {
				change("new value", 0, fmt.Sprintf("  NEW_VALUE_WITH_A_LONG_NAME_%d", i))
			} else {
				change("new field", 0, fmt.Sprintf("  newFieldWithALongName%d: [Int!]", i))
			}
			if lines[i] != "}" && name != "Last" && !strings.HasSuffix(lines[i], `"""`) &&
				strings.TrimSpace(lines[i]) != "id: ID!" &&
				!strings.HasSuffix(lines[i-1], `"""`) {
				change("removed", 1, "")
			}
		}
	}
	// Changes of one file that change the methods of a type of another file.
	for _, r := range [][3]string{
		{"z.graphql", "union Either = S | T", "union Either = S | T | Last"},
		{"z.graphql", "union Other = S | T", "union Other = Last | S | T"},
		{"a.graphql", "type Last {", "\"\"\"A new description\"\"\"\ntype Last {"},
	} {
		files := maps.Clone(mergeSchema)
		files[r[0]] = strings.Replace(files[r[0]], r[1], r[2], 1)
		res = append(res, mergeChange{r[2], files})
	}
	for _, name := range []string{"order_create", "order_delete"} {
		files := maps.Clone(mergeSchema)
		files[name+".graphql"] = "type New_" + name + " {\n  id: String\n}\n"
		res = append(res, mergeChange{"new file " + name, files})
	}
	return res
}

// TestMergeEveryPairOfChanges merges the models generated for every two of mergeChanges
// whose schemas merge, and compares the result with the models of the merged schema for some.
//
// It leaves out a known conflict: two new files whose hashes put them at the same place, which
// the names in mergeChanges avoid.
func TestMergeEveryPairOfChanges(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	dir := t.TempDir()
	changes := append(mergeChanges(), mergeChange{"base", mergeSchema})
	base := len(changes) - 1
	models := func(i int) string { return filepath.Join(dir, fmt.Sprintf("%d.go", i)) }
	schema := func(i int, file string) string {
		return filepath.Join(dir, fmt.Sprintf("%d-%s", i, file))
	}
	generate := modelsGenerator(t)
	for i, c := range changes {
		require.NoError(t, os.WriteFile(models(i), []byte(generate(c.files)), 0o600))
		for file, content := range c.files {
			require.NoError(t, os.WriteFile(schema(i, file), []byte(content), 0o600))
		}
	}

	// mergeSchemas returns the merged schema files of a and b, or nil if they conflict.
	mergeSchemas := func(a, b int) (map[string]string, error) {
		merged := maps.Clone(changes[a].files)
		for file, content := range changes[b].files {
			switch mergeSchema[file] {
			case content: // only a changes it, or no one
			case merged[file]:
				merged[file] = content
			default:
				out, clean, err := mergeFiles(schema(a, file), schema(base, file), schema(b, file))
				if err != nil || !clean {
					return nil, err
				}
				merged[file] = out
			}
		}
		return merged, nil
	}

	type result struct {
		a, b   int
		schema map[string]string // set for a conflict and for the compared pairs
		models string
		clean  bool
	}
	var results []*result
	for b := range base {
		for a := range b {
			results = append(results, &result{a: a, b: b})
		}
	}
	var g errgroup.Group
	g.SetLimit(runtime.GOMAXPROCS(0))
	for i, r := range results {
		g.Go(func() (err error) {
			r.models, r.clean, err = mergeFiles(models(r.a), models(base), models(r.b))
			if err == nil && (!r.clean || i%100 == 0) {
				r.schema, err = mergeSchemas(r.a, r.b)
			}
			return err
		})
	}
	require.NoError(t, g.Wait())

	var clean int
	var conflicts []string
	for _, r := range results {
		names := fmt.Sprintf("%q and %q", changes[r.a].name, changes[r.b].name)
		switch {
		case r.clean:
			clean++
			if r.schema != nil {
				require.Equal(t, generate(r.schema), r.models, names)
			}
		case r.schema != nil:
			conflicts = append(conflicts, names+" conflict:\n"+r.models)
		}
	}
	require.Greater(t, clean, len(results)/2, "most of the changes are independent")
	if len(conflicts) > 0 {
		t.Errorf("%d of %d pairs of changes conflict. "+
			"See \"Generated code must merge\" in RULES.md.\n%s",
			len(conflicts), len(results), conflicts[0])
	}
}

// TestMergeModels merges the models of two branches for cases that property-based tests found.
func TestMergeModels(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	const goField = "directive @goField(forceResolver: Boolean) on FIELD_DEFINITION\n"
	const embed = "directive @goEmbedInterface on INTERFACE\n"
	bind := func(name, goType string) func(*config.Config) {
		return func(c *config.Config) {
			c.Models[name] = config.TypeMapEntry{Model: config.StringList{goType}}
		}
	}
	const graphql = "github.com/99designs/gqlgen/graphql."
	for _, test := range []struct {
		name    string
		options func(*config.Config)
		schema  string
		// a and b each have a line of schema and what replaces it in the branch.
		a, b [2]string
	}{
		{
			name:    "the first enum and the first omittable field",
			options: func(c *config.Config) { c.NullableInputOmittable = true },
			schema:  "type A {\n  x: Int\n}\n\ninput In {\n  x: Int!\n}\n",
			a:       [2]string{"type A {", "enum Kind {\n  X\n}\n\ntype A {"},
			b:       [2]string{"  x: Int!", "  x: Int!\n  y: Int"},
		},
		{
			name:    "the first enum and the first time",
			options: bind("Time", graphql+"Time"),
			schema:  "scalar Time\n\ntype A {\n  x: Int\n}\n\ntype B {\n  x: Int!\n}\n",
			a:       [2]string{"type A {", "enum Kind {\n  X\n}\n\ntype A {"},
			b:       [2]string{"  x: Int!", "  x: Int!\n  y: Time"},
		},
		{
			name:    "fields before and after one with a resolver",
			options: func(c *config.Config) { c.OmitResolverFields = true },
			schema: goField + "type A {\n  x: Int\n" +
				"  slow: Int @goField(forceResolver: true)\n  y: Int\n}\n",
			a: [2]string{"  x: Int", "  x: Int\n  before: Int"},
			b: [2]string{"  y: Int", "  after: Int\n  y: Int"},
		},
		{
			name:    "fields before and after one of an interface with a resolver",
			options: func(c *config.Config) { c.OmitResolverFields = true },
			// The getters of an implementation are at another place than its fields.
			schema: goField + "interface Node {\n  x: Int\n" +
				"  slow: Int @goField(forceResolver: true)\n  y: Int\n}\n\n" +
				"type A implements Node {\n  x: Int\n  before: Int\n  slow: Int\n  after: Int\n  y: Int\n}\n",
			a: [2]string{"  x: Int\n  slow", "  x: Int\n  before: Int\n  slow"},
			b: [2]string{"true)\n", "true)\n  after: Int\n"},
		},
		{
			name:    "types before and after one bound to a Go type",
			options: bind("Bound", graphql+"Map"),
			schema:  "type A {\n  x: Int\n}\n\ntype Bound {\n  x: Int\n}\n\ntype C {\n  x: Int\n}\n",
			a:       [2]string{"type Bound {", "type Before {\n  x: Int\n}\n\ntype Bound {"},
			b:       [2]string{"type C {", "type After {\n  x: Int\n}\n\ntype C {"},
		},
		{
			name:    "types before and after a scalar",
			options: bind("Time", graphql+"Time"),
			schema:  "type A {\n  x: Int\n}\n\nscalar Time\n\ntype C {\n  x: Int\n}\n",
			a:       [2]string{"scalar Time", "type Before {\n  x: Int\n}\n\nscalar Time"},
			b:       [2]string{"type C {", "type After {\n  x: Int\n}\n\ntype C {"},
		},
		{
			name:    "members before and after one bound to a Go type",
			options: bind("Bound", graphql+"Map"),
			schema: "type A {\n  x: Int\n}\n\ntype B {\n  x: Int\n}\n\ntype Bound {\n  x: Int\n}\n\n" +
				"union U =\n  | Bound\n",
			a: [2]string{"  | Bound", "  | A\n  | Bound"},
			b: [2]string{"  | Bound\n", "  | Bound\n  | B\n"},
		},
		{
			name:    "a field of an embedded interface before the others, and another field",
			options: func(*config.Config) {},
			schema: embed + "interface Node @goEmbedInterface {\n  id: ID!\n}\n\n" +
				"type A implements Node {\n  x: Int\n  id: ID!\n  y: Int\n}\n",
			a: [2]string{
				"  id: ID!\n}\n\ntype A implements Node {",
				"  id: ID!\n  a: Int\n}\n\ntype A implements Node {\n  a: Int",
			},
			b: [2]string{"  y: Int", "  b: Int\n  y: Int"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			generate := modelsGenerator(t, test.options)
			dir := t.TempDir()
			merge := func(a, base, b string) (string, bool) {
				var paths []string
				for i, content := range []string{a, base, b} {
					paths = append(paths, filepath.Join(dir, strconv.Itoa(i)))
					require.NoError(t, os.WriteFile(paths[i], []byte(content), 0o600))
				}
				merged, clean, err := mergeFiles(paths[0], paths[1], paths[2])
				require.NoError(t, err)
				return merged, clean
			}
			files := func(change [2]string) map[string]string {
				require.Equal(t, 1, strings.Count(test.schema, change[0]), change[0])
				return map[string]string{
					"query.graphql":  "type Query {\n  ok: Boolean\n}\n",
					"schema.graphql": strings.Replace(test.schema, change[0], change[1], 1),
				}
			}
			base := files([2]string{test.schema, test.schema})
			a, b := files(test.a), files(test.b)
			// Changes of adjacent lines do not merge, so the merged schema is made here.
			merged := maps.Clone(base)
			merged["schema.graphql"] = strings.Replace(
				a["schema.graphql"], test.b[0], test.b[1], 1)
			require.NotEqual(t, a, merged)

			models, clean := merge(generate(a), generate(base), generate(b))
			require.True(t, clean, models)
			require.Equal(t, generate(merged), models)
		})
	}
}

// modelsGenerator returns a function that returns the models generated for schema files. Its
// calls share the loaded packages, as loading them takes most of the time.
func modelsGenerator(
	t *testing.T,
	options ...func(*config.Config),
) func(files map[string]string) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "models.go")
	var packages *code.Packages
	return func(files map[string]string) string {
		t.Helper()
		cfg := config.DefaultConfig()
		for _, option := range options {
			option(cfg)
		}
		cfg.Model = config.PackageConfig{Filename: filename, Package: "model"}
		for _, name := range slices.Sorted(maps.Keys(files)) {
			cfg.Sources = append(cfg.Sources, &ast.Source{Name: name, Input: files[name]})
		}
		// LoadSchema replaces the packages that are already set, and Init keeps them.
		require.NoError(t, cfg.LoadSchema())
		cfg.Packages = packages
		require.NoError(t, cfg.Init())
		packages = cfg.Packages
		require.NoError(t, New().(*Plugin).MutateConfig(cfg))
		models, err := os.ReadFile(filename)
		require.NoError(t, err)
		return string(models)
	}
}

// mergeFiles merges the changes from base to a and to b. The result has conflict markers
// unless clean is true.
func mergeFiles(a, base, b string) (merged string, clean bool, err error) {
	out, err := exec.Command("git", "merge-file", "-p", a, base, b).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 128 {
		return string(out), false, nil
	}
	return string(out), err == nil, err
}

// TestGoNamesDoNotDependOnTheSchemaOrder checks that the type whose GraphQL name comes first
// keeps the Go name that two types share, wherever the schema declares them.
func TestGoNamesDoNotDependOnTheSchemaOrder(t *testing.T) {
	const query = "type Query { a: Same_Name }\n"
	upper := "type SameName { upper: String }\n"
	lower := "type Same_Name { lower: String }\n"
	generate := modelsGenerator(t)
	for _, schema := range []string{query + upper + lower, query + lower + upper} {
		models := generate(map[string]string{"schema.graphql": schema})
		require.Regexp(t, `type SameName struct \{\n\tUpper `, models)
		require.Regexp(t, `type SameName0 struct \{\n\tLower `, models)
	}
}
