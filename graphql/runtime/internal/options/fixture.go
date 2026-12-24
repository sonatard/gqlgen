// Package options supplies the generated baseline for gqlgen.yml options that
// the runtime takes as bindings.
package options

import _ "embed"

//go:generate go run -tags gqlgen_table ../../../../codegen/testserver/tablemode/gen -config gqlgen.yml

//go:embed schema.graphql
var SDL string
