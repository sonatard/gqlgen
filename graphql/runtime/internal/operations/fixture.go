// Package operations supplies the generated baseline for runtime benchmarks.
package operations

import _ "embed"

//go:generate go run -tags gqlgen_table ../../../../codegen/testserver/tablemode/gen -config gqlgen.yml

//go:embed schema.graphql
var SDL string
