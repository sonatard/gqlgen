package modelgen

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"
)

func TestDeclarationsBySource(t *testing.T) {
	at := func(file string, start int) *ast.Position {
		return &ast.Position{Src: &ast.Source{Name: file}, Start: start}
	}
	b := &ModelBuild{
		Interfaces: []*Interface{{Name: "Node", position: at("order_create.graphql", 20)}},
		Models: []*Object{
			{Name: "Added"}, // by a hook
			{Name: "BaseNode", position: at("order_create.graphql", 20)},
			{Name: "Cancel", position: at("order_cancel.graphql", 0)},
			{Name: "Zebra", position: at("order_create.graphql", 10)},
			{Name: "Zone", position: at("user.graphql", 0)},
		},
		Enums: []*Enum{
			{Name: "AddedKind"}, // by a hook
			{Name: "Kind", position: at("order_create.graphql", 0)},
		},
		absent: []*absentType{{"Time", at("order_create.graphql", 15)}},
	}

	type source struct {
		name  string
		types []string
	}
	var got []source
	for _, s := range declarationsBySource(b) {
		res := source{name: s.Name}
		for _, d := range s.Declarations {
			switch {
			case d.Interface != nil:
				res.types = append(res.types, d.Interface.Name)
			case d.Model != nil:
				res.types = append(res.types, d.Model.Name)
			case d.Enum != nil:
				res.types = append(res.types, d.Enum.Name)
			default:
				res.types = append(res.types, "no "+d.Absent)
			}
		}
		got = append(got, res)
	}

	require.Len(t, got, 4)
	require.ElementsMatch(t, []source{
		{"order_cancel.graphql", []string{"Cancel"}},
		// In the order of the file, with the base struct after its interface.
		{"order_create.graphql", []string{"Kind", "Zebra", "no Time", "Node", "BaseNode"}},
		{"user.graphql", []string{"Zone"}},
	}, got[:3])
	require.Equal(t, source{"", []string{"Added", "AddedKind"}}, got[3], "types without a file")
}

func TestUnionMembers(t *testing.T) {
	union := &Interface{Name: "Union", members: []string{"Z", "Bound", "A"}}
	entity := &Interface{Name: "_Entity"} // derived from directives: it has no members
	a := &Object{Name: "A", Implements: []string{"Node", "Union", "_Entity"}}
	for _, name := range a.Implements {
		a.Implementations = append(a.Implementations, &Implementation{Interface: name})
	}
	z := &Object{Name: "Z", Implements: []string{"Union"}}
	b := &ModelBuild{
		Interfaces: []*Interface{{Name: "Node"}, union, entity},
		Models:     []*Object{a, {Name: "Other"}, z},
	}

	require.Equal(t, []unionMember{{Object: z}, {Absent: "Bound"}, {Object: a}},
		unionMembers(b, union), "in the order of the schema")
	require.Empty(t, unionMembers(b, entity))
	var own []string
	for _, impl := range ownImplementations(b, a) {
		own = append(own, impl.Interface)
	}
	require.Equal(t, []string{"Node", "_Entity"}, own)
	require.Len(t, a.Implementations, 3, "custom templates still get all of them")
}
