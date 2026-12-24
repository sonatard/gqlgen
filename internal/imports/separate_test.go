package imports

import (
	"go/format"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/internal/code"
)

func TestPruneSeparateImports(t *testing.T) {
	const (
		header = "// Code generated\n\npackage a\n\n"
		own    = "// Imports of the generated code"
		std    = "// Imports of the standard library"
		others = "// Imports of other packages"
	)
	for name, test := range map[string]struct{ src, want string }{
		"none": {
			header + "import (\n\t\"fmt\"\n)\n\ntype A int\n",
			header + own + "\n\n" + std + "\n\n" + others + "\n\ntype A int\n",
		},
		"standard library": {
			header + "import (\n\t\"io\"\n\t\"fmt\"\n)\n\nvar A fmt.Stringer\n\nvar B io.Reader\n",
			header + own + "\nimport (\n\t\"fmt\"\n)\n\n" + std + "\nimport (\n\t\"io\"\n)\n\n" + others +
				"\n\nvar A fmt.Stringer\n\nvar B io.Reader\n",
		},
		"other": {
			header + "import (\n\tb \"example.com/a\"\n)\n\nvar A b.A\n",
			header + own + "\n\n" + std + "\n\n" + others +
				"\nimport (\n\tb \"example.com/a\"\n)\n\nvar A b.A\n",
		},
		"both": {
			header + "import (\n\tb \"example.com/a\"\n\t\"fmt\"\n)\n\n" +
				"var A b.A\n\nvar B fmt.Stringer\n",
			header + own + "\nimport (\n\t\"fmt\"\n)\n\n" + std + "\n\n" + others +
				"\nimport (\n\tb \"example.com/a\"\n)\n\nvar A b.A\n\nvar B fmt.Stringer\n",
		},
	} {
		for _, skipGrouping := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				got, err := Prune(
					"a.go",
					[]byte(test.src),
					code.NewPackages(),
					PruneOptions{
						SeparateImports:    []string{"fmt"},
						SkipImportGrouping: skipGrouping,
					},
				)
				require.NoError(t, err)
				require.Equal(t, test.want, string(got))
				formatted, err := format.Source(got)
				require.NoError(t, err)
				require.Equal(t, test.want, string(formatted))
			})
		}
	}
}
