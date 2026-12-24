package subgraph

import (
	"errors"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/99designs/gqlgen/graphql/runtime/internal/names"
)

// KeyField describes a scalar leaf and its path in a representation.
type KeyField struct {
	Path []string
	Type string
}

func keyScalar(name string) bool {
	switch name {
	case "ID", "String", "Int", "Float", "Boolean":
		return true
	}
	return false
}

// ParseKey validates a key selection and returns its canonical path sequence.
func ParseKey(s *ast.Schema, def *ast.Definition, fields string) ([]KeyField, string, error) {
	doc, err := parser.ParseQuery(&ast.Source{Input: "{" + fields + "}"})
	if err != nil || len(doc.Operations) != 1 || len(doc.Fragments) != 0 {
		return nil, "", errors.New("malformed key on " + def.Name)
	}
	var parts []KeyField
	var names []string
	var visit func(*ast.Definition, ast.SelectionSet, []string) error
	visit = func(parent *ast.Definition, set ast.SelectionSet, path []string) error {
		for _, sel := range set {
			f, ok := sel.(*ast.Field)
			if !ok || f.Alias != f.Name || len(f.Directives) > 0 || len(f.Arguments) > 0 {
				return errors.New("invalid key selection on " + def.Name)
			}
			fd := parent.Fields.ForName(f.Name)
			if fd == nil || fd.Type.Elem != nil || len(fd.Arguments) > 0 {
				return errors.New("invalid key field " + parent.Name + "." + f.Name)
			}
			next := slices.Concat(path, []string{f.Name})
			if len(f.SelectionSet) > 0 && s.Types[fd.Type.Name()].Kind == ast.Object {
				if err := visit(s.Types[fd.Type.Name()], f.SelectionSet, next); err != nil {
					return err
				}
				continue
			}
			if len(f.SelectionSet) > 0 || !fd.Type.NonNull || !keyScalar(fd.Type.Name()) {
				return errors.New("unsupported key field " + f.Name)
			}
			parts = append(parts, KeyField{Path: next, Type: fd.Type.Name()})
			names = append(names, strings.Join(next, "."))
		}
		return nil
	}
	if err := visit(def, doc.Operations[0].SelectionSet, nil); err != nil {
		return nil, "", err
	}
	return parts, strings.Join(names, " "), nil
}

// Lookup records which Go lookup supplies a key in SDL declaration order.
type Lookup struct {
	Index  int
	Fields []KeyField
}

// MatchKeys matches each resolvable key exactly once, independent of registration order.
func MatchKeys(s *ast.Schema, name string, selections []string) ([]Lookup, error) {
	def := s.Types[name]
	keys := ResolvableKeys(def)
	if len(selections) == 0 || len(keys) != len(selections) || def.Kind != ast.Object {
		return nil, errors.New("expected one lookup per key on " + name)
	}
	byKey := make(map[string]int, len(keys))
	for i, sel := range selections {
		_, id, err := ParseKey(s, def, sel)
		if err != nil {
			return nil, err
		}
		if _, exists := byKey[id]; exists {
			return nil, errors.New("duplicate entity lookup on " + name)
		}
		byKey[id] = i
	}
	plans := make([]Lookup, 0, len(keys))
	for _, key := range keys {
		fields, id, err := ParseKey(s, def, key.Arguments.ForName("fields").Value.Raw)
		if err != nil {
			return nil, err
		}
		i, ok := byKey[id]
		if !ok {
			return nil, errors.New("missing lookup for " + name + "." + id)
		}
		delete(byKey, id)
		plans = append(plans, Lookup{Index: i, Fields: fields})
	}
	return plans, nil
}

// BatchField finds an unambiguous non-null scalar in the representation.
func BatchField(def *ast.Definition, name string) *ast.FieldDefinition {
	i := names.Find(len(def.Fields), func(i int) names.Field {
		return names.Field{Name: def.Fields[i].Name, Exported: true}
	}, name, "")
	if i < 0 {
		return nil
	}
	f := def.Fields[i]
	if f.Type.Elem != nil || !f.Type.NonNull || !keyScalar(f.Type.Name()) {
		return nil
	}
	return f
}

// InterfaceKey selects the single ID key supported by interface lookups.
func InterfaceKey(def *ast.Definition, name string) (string, error) {
	keys := ResolvableKeys(def)
	if len(keys) != 1 || def.Kind != ast.Interface {
		return "", errors.New("invalid interface entity " + name)
	}
	key := strings.TrimSpace(keys[0].Arguments.ForName("fields").Value.Raw)
	if f := def.Fields.ForName(key); f == nil || f.Type.String() != "ID!" {
		return "", errors.New("expected ID key on " + name)
	}
	return key, nil
}

// BatchKey checks that a flat batch representation contains a complete
// resolvable key. Extra preloaded scalar fields are allowed.
func BatchKey(s *ast.Schema, def *ast.Definition, fields map[string]bool) error {
	for _, key := range ResolvableKeys(def) {
		parts, _, err := ParseKey(s, def, key.Arguments.ForName("fields").Value.Raw)
		if err != nil {
			return err
		}
		complete := true
		for _, part := range parts {
			if len(part.Path) != 1 || !fields[part.Path[0]] {
				complete = false
				break
			}
		}
		if complete {
			return nil
		}
	}
	return errors.New("missing representation key for " + def.Name)
}

// Requirements returns the external fields preloaded by non-batch lookups.
func Requirements(s *ast.Schema, def *ast.Definition) ([]KeyField, error) {
	var required []KeyField
	for _, f := range def.Fields {
		d := f.Directives.ForName("requires")
		if d == nil {
			continue
		}
		parts, _, err := ParseKey(s, def, d.Arguments.ForName("fields").Value.Raw)
		if err != nil {
			return nil, err
		}
		for _, p := range parts {
			if def.Fields.ForName(p.Path[0]).Directives.ForName("external") == nil {
				return nil, errors.New("expected an external field for " + def.Name + "." + f.Name)
			}
		}
		required = append(required, parts...)
	}
	return required, nil
}

// EntityDirective reports metadata consumed by the federation linker.
func EntityDirective(name string) bool {
	switch name {
	case "external", "requires", "computedRequires", "goField":
		return true
	}
	return false
}
