package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/packages"
)

// Load the real runtime API so changes to generic signatures also exercise
// the analyzer. The fixture is type-checked without executing its bad calls.
func analyze(t *testing.T, fixture string) ([]string, []string) {
	t.Helper()
	pkgs, err := packages.Load(&packages.Config{Mode: packages.LoadSyntax}, "./testdata/"+fixture)
	require.NoError(t, err)
	require.Len(t, pkgs, 1)
	p := pkgs[0]
	require.Empty(t, p.Errors)
	var messages, files []string
	pass := &analysis.Pass{
		Analyzer: analyzer, Fset: p.Fset, Files: p.Syntax, Pkg: p.Types, TypesInfo: p.TypesInfo,
		Report: func(d analysis.Diagnostic) {
			messages = append(messages, d.Message)
			files = append(files, filepath.Base(p.Fset.Position(d.Pos).Filename))
		},
	}
	_, err = analyzer.Run(pass)
	require.NoError(t, err)
	return messages, files
}

func TestAnalyzer(t *testing.T) {
	messages, _ := analyze(t, "sample")
	require.Len(t, messages, 10)
	require.Equal(t, []string{
		"missing resolver for Root.user",
		"Root.user returns unregistered OBJECT User",
		"duplicate resolver for Root.user",
		"unknown Query field \"another\"",
		"Root.user returns unregistered OBJECT User",
		"Root.user.id (ID!) expects string, got int",
		"Root.user result (User) expects *user, got user",
		"Query.count.limit (Int) expects *int, got int",
		"Query.count result (Int!) expects int, got string",
	}, messages[:9])
	require.Contains(t, messages[9], "invalid GraphQL schema")
}

func TestEmbeddedModels(t *testing.T) {
	messages, files := analyze(t, "embedded")
	require.Equal(t, []string{
		"User.name (String!) expects string, got *string",
		"User.email has no matching exported Go field (schemas/user schema.graphqls:5)",
		"User.friends ([User!]!) expects []*User, got []User",
		"Filter.limit (Int) expects *int, got int",
		"Filter.tags ([String!]!) expects []string, got []*string",
		"missing resolver for Query.user (schemas/user schema.graphqls:1)",
		"User.id matches multiple exported Go fields",
	}, messages)
	require.Equal(t, []string{"models.go", "register.go", "models.go", "models.go", "models.go", "register.go", "register.go"}, files)
}

func TestAbstractTypesAndDirectives(t *testing.T) {
	messages, _ := analyze(t, "types")
	require.ElementsMatch(t, []string{
		"Node is missing an Object registration for Book",
		"Author (*invalid) does not implement Node",
		"Result is missing an Object registration for Book",
		"Author (*invalid) does not implement Result",
		"scalar Code requires UnmarshalGQL(any) error on *invalidCode",
		"@validate.limit (Int!) expects int, got *int",
		"@validate.tags ([String!]) expects []string, got []*string",
		"duplicate directive @validate",
		"unknown directive @absent",
		"Result cannot distinguish Book and Author with the same Go model",
		"missing directive @validate used on Filter",
		"unsupported directive location FIELD for @deny",
		"Book.label parent expects *book, got *author",
		"Book.label.prefix (String!) expects string, got int",
		"Book.title result (String!) expects string, got *string",
		"Book.names result ([String!]!) expects []string, got string",
		"missing directive @guard used on Query.n",
		"missing directive @limit used on Query.n.x",
		"Query.node returns unregistered INTERFACE Node",
		"enum State requires UnmarshalGQL(any) error on *invalidCode",
		"Ticket.state (State!) expects invalidCode, got string",
		"Book.label.prefix (String!) expects string, got int",
	}, messages)
}

func TestInputField(t *testing.T) {
	messages, _ := analyze(t, "setters")
	require.Len(t, messages, 1)
	require.Contains(t, messages[0], "Form.text value")
}

func TestAdvancedBindings(t *testing.T) {
	messages, _ := analyze(t, "advanced")
	require.ElementsMatch(t, []string{
		"Item.a.count (String!) expects string, got int",
		"Item.b result (Int!) expects int, got string",
		"Item.c.count (Boolean!) expects bool, got int",
		"OptionalString Item.d requires a nullable String without arguments",
		"unsupported directive location FIELD_DEFINITION for @log",
		"unknown directive @unknown",
	}, messages)
}

func TestBindingGroups(t *testing.T) {
	messages, files := analyze(t, "groups")
	require.Equal(t, []string{
		"duplicate resolver for Query.count",
		"missing resolver for Query.total",
		"Query.count result (String!) expects string, got int",
	}, messages)
	require.Equal(t, []string{"books.go", "schema.go", "books.go"}, files)
}
