// Package directives shares binding validation between runtime and gqlgencheck.
package directives

import (
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// Unsupported returns the first unsupported location. A directive used on a
// field or input may also declare type locations. Applications on those types
// are checked separately when linking models.
func Unsupported(def *ast.DirectiveDefinition) ast.DirectiveLocation {
	supported := false
	for _, loc := range def.Locations {
		switch loc {
		case ast.LocationFieldDefinition,
			ast.LocationArgumentDefinition,
			ast.LocationInputFieldDefinition,
			ast.LocationInputObject,
			ast.LocationObject,
			ast.LocationInterface:
			supported = true
		case ast.LocationScalar, ast.LocationEnum:
		default:
			return loc
		}
	}
	if !supported && len(def.Locations) > 0 {
		return def.Locations[0]
	}
	return ""
}

// UnsupportedExecutable returns the first location without an execution hook.
func UnsupportedExecutable(def *ast.DirectiveDefinition) ast.DirectiveLocation {
	for _, loc := range def.Locations {
		switch loc {
		case ast.LocationField, ast.LocationQuery, ast.LocationMutation, ast.LocationSubscription:
		default:
			return loc
		}
	}
	return ""
}

// Linked reports whether the linker itself reads the directive, so that an
// application cannot declare it as having no runtime behavior.
func Linked(name string) bool { return name == "goField" || name == "subscriptionContext" }

// Generator lists the directives that only shape the models gqlgen generates.
// Registrations name the Go types, so uses without a binding have no effect.
var Generator = []string{"goModel", "goExtraField", "goTag", "goEnum"}

// GoField holds the generator options that also constrain a runtime binding.
type GoField struct {
	// Name is the Go field that stores the value.
	Name string
	// Type is the fully qualified Go type of the field, with an optional *.
	Type string
	// ForceResolver requires an explicit resolver binding.
	ForceResolver bool
	// Batch requires a batch resolver even when forceResolver is false.
	Batch bool
}

// ParseGoField reads @goField. The omittable and forceGenerate arguments only
// shape generated models, which the runtime checks through their Go types. It
// reports false for other directives and for options without a runtime
// equivalent, which need an explicit directive binding.
func ParseGoField(d *ast.Directive) (GoField, bool) {
	var g GoField
	if d == nil || d.Name != "goField" {
		return g, false
	}
	for _, a := range d.Arguments {
		switch {
		case a.Name == "name" && a.Value.Kind == ast.StringValue && a.Value.Raw != "":
			g.Name = a.Value.Raw
		case a.Name == "type" && a.Value.Kind == ast.StringValue && a.Value.Raw != "":
			g.Type = a.Value.Raw
		case a.Name == "batch" && a.Value.Kind == ast.BooleanValue:
			g.Batch = a.Value.Raw == "true"
		case a.Name == "forceResolver" && a.Value.Kind == ast.BooleanValue:
			g.ForceResolver = a.Value.Raw == "true"
		case (a.Name == "autoBindGetterHaser" || a.Name == "omittable" || a.Name == "forceGenerate") && a.Value.Kind == ast.BooleanValue:
		default:
			return GoField{}, false
		}
	}
	return g, true
}

// BatchError checks a batch annotation on a linked field. Interface fields
// are resolved on their concrete objects and never linked independently.
func BatchError(s *ast.Schema, parent *ast.Definition, key string, batch, reference bool) string {
	if parent == s.Query || parent == s.Mutation || parent == s.Subscription ||
		parent.Kind == ast.InputObject {
		return "batch resolver is not supported for " + key
	}
	if reference {
		_, name, _ := strings.Cut(key, ".")
		f := parent.Fields.ForName(name)
		if s.Query == nil || f.Type.NamedType != s.Query.Name || len(f.Arguments) != 0 {
			return "invalid BatchQueryReference for " + key
		}
	} else if !batch {
		return key + " requires Batch, BatchArg or BatchQueryReference"
	}
	return ""
}

// TypeMatches reports whether a Go type fits the @goField type want. got is
// its qualified name without a pointer. A leading * in want requires a
// pointer. Without one, a nullable field can also hold a pointer.
func TypeMatches(want, got string, pointer, slice bool, t *ast.Type) bool {
	base, star := strings.CutPrefix(want, "*")
	if base != got || slice != (t.Elem != nil) {
		return false
	}
	return pointer == star || (pointer && !t.NonNull && !slice)
}

// FieldType returns the Go model type required by @goField, if any.
func FieldType(d *ast.Directive) string {
	g, _ := ParseGoField(d)
	return g.Type
}
