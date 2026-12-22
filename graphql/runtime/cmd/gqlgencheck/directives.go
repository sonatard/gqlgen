package main

import (
	"go/ast"
	"go/types"
	"slices"

	gql "github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/tools/go/analysis"

	"github.com/99designs/gqlgen/graphql/runtime/internal/directives"
	"github.com/99designs/gqlgen/graphql/runtime/internal/subgraph"
)

func checkDirectives(
	pass *analysis.Pass,
	s *gql.Schema,
	c *ast.CallExpr,
	models map[string]registration,
	regs []registration,
	complete, federated bool,
	overrides map[string]string,
) {
	seen := map[string]bool{}
	for _, reg := range regs {
		at := reg.at
		if seen[reg.name] {
			pass.Reportf(at, "duplicate directive @%s", reg.name)
			continue
		}
		seen[reg.name] = true
		def := s.Directives[reg.name]
		if def == nil {
			pass.Reportf(at, "unknown directive @%s", reg.name)
			continue
		}
		if reg.kind == "SkipDirective" && directives.Linked(reg.name) {
			pass.Reportf(at, "cannot skip directive @%s", reg.name)
		}
		if reg.kind == "MissingDirective" || reg.kind == "SkipDirective" {
			continue
		}
		validate := directives.Unsupported
		if reg.kind == "ExecutableDirective" {
			validate = directives.UnsupportedExecutable
		}
		if location := validate(def); location != "" {
			pass.Reportf(at, "unsupported directive location %s for @%s", location, reg.name)
		}
		if reg.nilFn {
			pass.Reportf(reg.fn, "nil directive @%s", reg.name)
			continue
		}
		sig := reg.typ.(*types.Signature)
		checkArgs(
			pass,
			reg.fn,
			"@"+reg.name,
			def.Arguments,
			s,
			models,
			sig.Params().At(3).Type(),
			complete,
			false,
		)
	}
	if !complete {
		return
	}
	for _, name := range directives.Generator {
		seen[name] = true
	}
	// Only applied directives need an implementation. Match the locations
	// visited by the runtime and report each missing registration once.
	missing := func(dirs gql.DirectiveList, where string, root *gql.Definition) {
		for _, d := range dirs {
			model := root != nil && root != s.Query && root != s.Mutation && root != s.Subscription
			if g, ok := directives.ParseGoField(
				d,
			); ok && root != nil && !seen[d.Name] &&
				(g.Batch || g.Type == "" || model) {
				if g.Batch {
					kind := overrides[where]
					msg := directives.BatchError(s, root, where,
						kind == "Batch" || kind == "BatchArg", kind == "BatchQueryReference")
					if msg != "" {
						pass.Reportf(c.Pos(), "%s", msg)
					}
					continue
				}
				if model && g.ForceResolver &&
					(overrides[where] == "" || overrides[where] == "StoredField") {
					pass.Reportf(c.Pos(), "missing resolver for %s", where)
				}
				continue
			}
			if federated && root != nil && len(subgraph.ResolvableKeys(root)) > 0 &&
				subgraph.EntityDirective(d.Name) {
				continue
			}
			if d.Name == "deprecated" ||
				(root != nil && root == s.Subscription && d.Name == "subscriptionContext") ||
				seen[d.Name] {
				continue
			}
			seen[d.Name] = true
			pass.Reportf(c.Pos(), "missing directive @%s used on %s", d.Name, where)
		}
	}
	var names []string
	for name, def := range s.Types {
		reg := models[name]
		if reg.kind == "Enum" || reg.kind == "Scalar" ||
			(reg.kind == "ScalarFunc" && def.Kind == gql.Enum) {
			names = append(names, name)
			continue
		}
		if reg.kind == "MapObject" || def.BuiltIn ||
			def.Kind != gql.Object && def.Kind != gql.InputObject && def.Kind != gql.Interface {
			continue
		}
		if def == s.Query || def == s.Mutation || def == s.Subscription || models[name].typ != nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		def := s.Types[name]
		if def.IsLeafType() {
			missing(def.Directives, name, nil)
			continue
		}
		if !federated || def.Directives.ForName("key") == nil {
			missing(def.Directives, name, nil)
		}
		if def.Kind == gql.Interface {
			continue
		}
		for _, f := range def.Fields {
			key := name + "." + f.Name
			missing(f.Directives, key, def)
			for _, arg := range f.Arguments {
				missing(arg.Directives, key+"."+arg.Name, nil)
			}
		}
	}
}
