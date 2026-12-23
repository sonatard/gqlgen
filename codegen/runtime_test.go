package codegen

import (
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/codegen/config"
)

func TestRuntimeMissingCodecs(t *testing.T) {
	def := &ast.Definition{Name: "Code", Kind: ast.Scalar}
	ref := &config.TypeReference{
		Definition: def, GQL: ast.NamedType("Code", nil), GO: types.Typ[types.Int],
	}
	obj := &Object{Definition: &ast.Definition{Name: "Query", Kind: ast.Object}}
	obj.Fields = []*Field{{
		Object: obj, FieldDefinition: &ast.FieldDefinition{Name: "find", Type: ref.GQL},
		TypeReference: ref,
		Args: []*FieldArgument{{
			ArgumentDefinition: &ast.ArgumentDefinition{Name: "id", Type: ref.GQL},
			TypeReference:      ref,
		}},
	}}
	input := &Object{Definition: &ast.Definition{Name: "Filter", Kind: ast.InputObject}}
	input.Fields = []*Field{{
		Object: input, FieldDefinition: &ast.FieldDefinition{Name: "id", Type: ref.GQL},
		TypeReference: ref,
	}}
	_, err := PrepareRuntime(&Data{
		Config: config.DefaultConfig(), Schema: &ast.Schema{},
		Objects: Objects{obj}, Inputs: Objects{input},
	})
	for _, path := range []string{"Filter.id", "Query.find", "Query.find(id)"} {
		require.ErrorContains(t, err, path+": Code (int): no scalar codec")
	}
}

func TestRuntimeReportsAllUnsupportedFields(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Models = config.TypeMap{
		"Example": {Fields: map[string]config.TypeMapField{"a": {AutoBindGetterHaser: new(true)}}},
	}
	obj := &Object{Definition: &ast.Definition{Name: "Example", Kind: ast.Object}}
	for _, name := range []string{"z", "a"} {
		obj.Fields = append(obj.Fields, &Field{
			Object: obj, GoFieldType: GoFieldMap,
			FieldDefinition: &ast.FieldDefinition{Name: name, Type: ast.NamedType("Int", nil)},
		})
	}
	_, err := PrepareRuntime(&Data{Config: cfg, Schema: &ast.Schema{}, Objects: Objects{obj}})
	require.EqualError(
		t,
		err,
		"exec.mode: runtime: Example.a: autoBindGetterHaser is not supported\n"+
			"exec.mode: runtime: Example.a: map objects only support nullable String fields\n"+
			"exec.mode: runtime: Example.z: map objects only support nullable String fields",
	)
}
