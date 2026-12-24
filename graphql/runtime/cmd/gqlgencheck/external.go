package main

import (
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/types"
	"io"
	"os"
	"strings"

	gql "github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/packages"
)

// External SDL is not an input to go vet's package cache. Read it in a
// separate command so an SDL-only change always triggers a fresh check.
func checkCommand(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("gqlgencheck check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var paths []string
	flags.Func(
		"schema",
		"GraphQL schema file (repeat for multiple files)",
		func(path string) error {
			if path == "" {
				return errors.New("empty schema path")
			}
			paths = append(paths, path)
			return nil
		},
	)
	name := flags.String("func", "", "function containing the registration (required if ambiguous)")
	flags.Usage = func() {
		fmt.Fprintln(
			stderr,
			"usage: gqlgencheck check -schema file [-schema file ...] [-func name] package",
		)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if len(paths) == 0 || flags.NArg() != 1 {
		flags.Usage()
		return 2
	}
	if err := checkExternal(paths, flags.Arg(0), *name, stderr); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func checkExternal(paths []string, pattern, name string, stderr io.Writer) error {
	sources := make([]*gql.Source, len(paths))
	for i, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sources[i] = &gql.Source{Name: path, Input: string(data)}
	}
	pkgs, err := packages.Load(&packages.Config{Mode: packages.LoadSyntax}, pattern)
	if err != nil {
		return err
	}
	if len(pkgs) != 1 {
		return fmt.Errorf("expected one registration package, got %d", len(pkgs))
	}
	p := pkgs[0]
	if len(p.Errors) > 0 {
		return p.Errors[0]
	}
	count := 0
	pass := &analysis.Pass{
		Analyzer: analyzer, Fset: p.Fset, Files: p.Syntax, Pkg: p.Types, TypesInfo: p.TypesInfo,
		ImportObjectFact: externalGroups(),
		Report: func(d analysis.Diagnostic) {
			count++
			fmt.Fprintf(stderr, "%s: %s\n", p.Fset.Position(d.Pos), d.Message)
		},
	}
	var calls []*ast.CallExpr
	visitSchemas(pass, name, func(call *ast.CallExpr) { calls = append(calls, call) })
	if len(calls) != 1 {
		return fmt.Errorf(
			"expected one runtime schema constructor call in %s, found %d (select the registration function with -func)",
			p.PkgPath,
			len(calls),
		)
	}
	schema, err := loadSchema(pass, calls[0], sources...)
	if err != nil {
		return err
	}
	if !check(pass, calls[0], schema) {
		pass.Reportf(
			calls[0].Pos(),
			"cannot verify all registrations: use direct bindings or static registration groups with constant names",
		)
	}
	if count > 0 {
		return fmt.Errorf(
			"schema check failed for %s (%d errors)",
			strings.Join(paths, ", "),
			count,
		)
	}
	return nil
}

// The standalone command has no vet driver. Load only the helper packages
// referenced by the selected constructor and reuse the same fact format.
func externalGroups() func(types.Object, analysis.Fact) bool {
	cache := map[string]map[string]*groupFact{}
	return func(obj types.Object, dst analysis.Fact) bool {
		if obj.Pkg() == nil {
			return false
		}
		path := obj.Pkg().Path()
		groups, loaded := cache[path]
		if !loaded {
			groups = map[string]*groupFact{}
			cache[path] = groups
			pkgs, err := packages.Load(&packages.Config{Mode: packages.LoadSyntax}, path)
			if err != nil || len(pkgs) != 1 || len(pkgs[0].Errors) != 0 {
				return false
			}
			p := pkgs[0]
			exportGroups(
				&analysis.Pass{
					Fset:      p.Fset,
					Files:     p.Syntax,
					TypesInfo: p.TypesInfo,
					ExportObjectFact: func(fn types.Object, fact analysis.Fact) {
						groups[fn.Name()] = fact.(*groupFact)
					},
				},
			)
		}
		fact := groups[obj.Name()]
		if fact == nil {
			return false
		}
		*dst.(*groupFact) = *fact
		return true
	}
}
