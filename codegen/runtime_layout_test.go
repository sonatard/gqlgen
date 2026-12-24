package codegen

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/graphql/runtime"
)

// The generated code lists the files in the order of a hash, and must still load them in the
// order in which gqlgen did, whatever the patterns of the schema in the config.
func TestRuntimeLayoutKeepsOrderOfSources(t *testing.T) {
	names := []string{
		"../z/a.graphql", "../z/b.graphql", "../a/order/new.graphql", "../a/order-list.graphql",
		"../m.graphql", "prelude.graphql", "federation/entity.graphql",
	}
	r := &runtimeData{Data: &Data{Config: &config.Config{}, Schema: &ast.Schema{}}}
	for _, name := range names {
		r.Config.Sources = append(r.Config.Sources, &ast.Source{Name: name})
		r.AugmentedSources = append(r.AugmentedSources, AugmentedSource{RelativePath: name})
	}
	require.NoError(t, r.layOut())

	var generated []runtime.SchemaSource
	for _, slot := range r.FileSlots() {
		for _, f := range slot.Items {
			generated = append(generated, runtime.SchemaSource{Source: f.source, Run: f.Run})
		}
	}
	require.Len(t, generated, len(names))
	require.NotEqual(t, names[0], generated[0].Source.Name, "the files are in the order of a hash")
	require.Equal(t, r.Config.Sources, runtime.SortSources(generated...))
}
