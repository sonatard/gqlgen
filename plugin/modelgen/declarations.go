package modelgen

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"slices"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/codegen/templates"
)

// declaration is a type that models.gotpl generates, or the name of one that it does not: exactly
// one of its fields is set.
type declaration struct {
	Interface *Interface
	Model     *Object
	Enum      *Enum
	Absent    string
}

// sourceDeclarations holds the types generated for one schema file, in the order in which
// the file declares them.
type sourceDeclarations struct {
	// Name is the name of the schema file, or empty for the types that no file declares,
	// such as those that a BuildMutateHook adds.
	Name         string
	Declarations []declaration

	hash [sha256.Size]byte
}

// declarationsBySource groups the types of b by schema file, so that the models that two
// branches generate merge when their schemas do. The order of the names would put types
// next to each other that the schema declares far apart.
//
// The files are in the order of the hashes of their names: files that two branches add
// often have similar names, such as order_create.graphql and order_cancel.graphql, and
// would be at the same place of the generated file in the order of the names.
func declarationsBySource(b *ModelBuild) []*sourceDeclarations {
	type positioned struct {
		declaration
		start int
	}
	bySource := map[string][]positioned{}
	add := func(p *ast.Position, d declaration) {
		var name string
		var start int
		if p != nil && p.Src != nil {
			name, start = p.Src.Name, p.Start
		}
		bySource[name] = append(bySource[name], positioned{d, start})
	}
	for _, it := range b.Interfaces {
		add(it.position, declaration{Interface: it})
	}
	for _, model := range b.Models {
		add(model.position, declaration{Model: model})
	}
	for _, enum := range b.Enums {
		add(enum.position, declaration{Enum: enum})
	}
	for _, t := range b.absent {
		add(t.position, declaration{Absent: t.name})
	}

	res := make([]*sourceDeclarations, 0, len(bySource))
	for name, types := range bySource {
		// Stable, for the types without a position and for the base struct of an interface,
		// which has the position of the interface.
		slices.SortStableFunc(types, func(a, b positioned) int {
			return cmp.Compare(a.start, b.start)
		})
		source := &sourceDeclarations{Name: name, hash: sha256.Sum256([]byte(name))}
		for _, t := range types {
			source.Declarations = append(source.Declarations, t.declaration)
		}
		res = append(res, source)
	}
	slices.SortFunc(res, func(a, b *sourceDeclarations) int {
		if (a.Name == "") != (b.Name == "") {
			return cmp.Compare(b.Name, a.Name) // the types without a file come last
		}
		return bytes.Compare(a.hash[:], b.hash[:])
	})
	return res
}

// unionMember is a member of a union with a model, or the name of one without.
type unionMember struct {
	Object *Object
	Absent string
}

// unionMembers returns the models whose methods that mark them as members of it the template
// declares with it, in the order of the schema. A type that a branch adds to a union changes
// the schema file of the union only, so the method belongs there, not to the type. It
// returns nil for an interface, which its types name in their own declaration.
func unionMembers(b *ModelBuild, it *Interface) []unionMember {
	if it.members == nil {
		return nil
	}
	models := map[string]*Object{}
	for _, model := range b.Models {
		if slices.Contains(model.Implements, it.Name) {
			models[model.Name] = model
		}
	}
	var res []unionMember
	for _, name := range it.members {
		if model := models[name]; model != nil {
			res = append(res, unionMember{Object: model})
		} else {
			res = append(res, unionMember{Absent: name})
		}
	}
	for _, model := range b.Models { // those that a hook adds
		if models[model.Name] == model && !slices.Contains(it.members, model.Name) {
			res = append(res, unionMember{Object: model})
		}
	}
	return res
}

// ownImplementations returns the Implementations of model without those that unionMembers
// covers.
func ownImplementations(b *ModelBuild, model *Object) []*Implementation {
	return slices.DeleteFunc(slices.Clone(model.Implementations), func(i *Implementation) bool {
		return slices.ContainsFunc(b.Interfaces, func(it *Interface) bool {
			return it.Name == i.Interface && it.members != nil
		})
	})
}

// reserveGoNames asks for the Go names of the types and enum values of b in the order of
// its lists. The first of two GraphQL names with the same Go name keeps it, so the names
// would otherwise depend on the order in which the template declares the types.
func reserveGoNames(b *ModelBuild) {
	for _, it := range b.Interfaces {
		templates.ToGoModelName(it.Name)
		for _, name := range it.Implements {
			templates.ToGoModelName(name)
		}
	}
	for _, model := range b.Models {
		templates.ToGoModelName(model.Name)
		for _, impl := range model.Implementations {
			templates.ToGoModelName(impl.Interface)
		}
	}
	for _, enum := range b.Enums {
		templates.ToGoModelName(enum.Name)
		for _, value := range enum.Values {
			templates.ToGoModelName(enum.Name, value.Name)
		}
	}
}
