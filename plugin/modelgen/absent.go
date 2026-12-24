package modelgen

import (
	"slices"

	"github.com/vektah/gqlparser/v2/ast"
)

// The models leave out some types and fields of the schema. The template declares a comment at
// their places: without it, the code that two branches add before and after one of them would be
// at the same place of the models, and would not merge.

// absentType is a type of the schema for which the template generates nothing, such as one that
// the config binds to a Go type.
type absentType struct {
	name     string
	position *ast.Position
}

// absentField is a field of the schema that the model does not declare, such as one with a
// resolver.
type absentField struct {
	name   string
	before *Field // the next field that the model declares, or nil
}

// absentFields collects the absent fields of a type while its fields are generated in order.
type absentFields struct {
	fields []*absentField
	last   int // the number of fields whose next field is known
}

func (a *absentFields) skip(name string) {
	a.fields = append(a.fields, &absentField{name: name})
}

func (a *absentFields) declare(f *Field) {
	for _, absent := range a.fields[a.last:] {
		absent.before = f
	}
	a.last = len(a.fields)
}

// fieldLine is a field, or the name of one that is absent. Neither it nor getterLine and
// unionMember embed what they hold: a template looks up a promoted field by a search of the
// embedded structs, which allocates each time.
type fieldLine struct {
	Field  *Field
	Absent string
}

// fieldLines returns fields with the absent ones at their places. Those whose next field a hook
// has removed come last.
func fieldLines(fields []*Field, absent []*absentField) []fieldLine {
	res := make([]fieldLine, 0, len(fields)+len(absent))
	for _, f := range fields {
		for _, a := range absent {
			if a.before == f {
				res = append(res, fieldLine{Absent: a.name})
			}
		}
		res = append(res, fieldLine{Field: f})
	}
	for _, a := range absent {
		if a.before == nil || !slices.Contains(fields, a.before) {
			res = append(res, fieldLine{Absent: a.name})
		}
	}
	return res
}

// getterLine is a getter, or the name of an interface field without one.
type getterLine struct {
	Getter *Getter
	Absent string
}

// getterLines returns the getters of impl with a line for each field of its interface that has
// none, because the interface does not declare it or because another interface has the getter.
func getterLines(b *ModelBuild, impl *Implementation) []getterLine {
	i := slices.IndexFunc(
		b.Interfaces,
		func(it *Interface) bool { return it.Name == impl.Interface },
	)
	if i < 0 {
		return nil // bound or unknown: no getters
	}
	var res []getterLine
	for _, line := range fieldLines(b.Interfaces[i].Fields, b.Interfaces[i].absent) {
		if line.Field == nil {
			res = append(res, getterLine{Absent: line.Absent})
			continue
		}
		g := slices.IndexFunc(impl.Getters, func(g *Getter) bool { return g.source == line.Field })
		if g < 0 {
			res = append(res, getterLine{Absent: line.Field.Name})
			continue
		}
		res = append(res, getterLine{Getter: impl.Getters[g]})
	}
	return res
}
