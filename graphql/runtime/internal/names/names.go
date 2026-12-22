// Package names matches GraphQL names to Go struct fields. The runtime and
// gqlgencheck share it so both accept the same models.
package names

import (
	"reflect"
	"strings"
)

// Field describes a struct field from either reflect or go/types.
type Field struct {
	Name     string
	Tag      string
	Exported bool
	Embedded bool
}

// Results of Find when no single field matches.
const (
	Missing   = -1
	Ambiguous = -2
)

// Find returns the index of the field matching name. A field whose struct
// tag names the GraphQL field comes first, as with gqlgen's struct_tag. Then
// names match without regard to case, and finally without underscores.
func Find(n int, field func(int) Field, name, tag string) int {
	if tag != "" {
		slot := find(n, field, func(f Field) bool {
			value, ok := reflect.StructTag(f.Tag).Lookup(tag)
			value, _, _ = strings.Cut(value, ",")
			return ok && !f.Embedded && strings.EqualFold(trim(value), trim(name))
		})
		if slot != Missing {
			return slot
		}
	}
	slot := find(n, field, func(f Field) bool { return strings.EqualFold(f.Name, name) })
	if slot != Missing {
		return slot
	}
	return find(n, field, func(f Field) bool { return strings.EqualFold(trim(f.Name), trim(name)) })
}

func find(n int, field func(int) Field, match func(Field) bool) int {
	slot := Missing
	for i := range n {
		f := field(i)
		if !f.Exported || !match(f) {
			continue
		}
		if slot != Missing {
			return Ambiguous
		}
		slot = i
	}
	return slot
}

func trim(s string) string { return strings.ReplaceAll(s, "_", "") }
