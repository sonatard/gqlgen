// Package directives shares binding validation between runtime and gqlgencheck.
package directives

import "github.com/vektah/gqlparser/v2/ast"

// Unsupported returns the first unsupported location. A directive used on a
// field or input may also declare type locations. Applications on those types
// are checked separately when linking models.
func Unsupported(def *ast.DirectiveDefinition) ast.DirectiveLocation {
	supported := false
	for _, loc := range def.Locations {
		switch loc {
		case ast.LocationFieldDefinition, ast.LocationArgumentDefinition, ast.LocationInputFieldDefinition,
			ast.LocationInputObject, ast.LocationObject, ast.LocationInterface:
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

// ForceResolver recognizes the generator marker that can be satisfied by
// an explicit resolver binding. FieldType handles the separate type-only form.
func ForceResolver(d *ast.Directive) bool {
	if d.Name != "goField" || len(d.Arguments) != 1 {
		return false
	}
	a := d.Arguments[0]
	return a.Name == "forceResolver" && a.Value.Kind == ast.BooleanValue && a.Value.Raw == "true"
}

// FieldType recognizes a fully qualified Go model type on a stored field.
func FieldType(d *ast.Directive) string {
	if d == nil || d.Name != "goField" || len(d.Arguments) != 1 {
		return ""
	}
	a := d.Arguments[0]
	if a.Name != "type" || a.Value.Kind != ast.StringValue {
		return ""
	}
	return a.Value.Raw
}
