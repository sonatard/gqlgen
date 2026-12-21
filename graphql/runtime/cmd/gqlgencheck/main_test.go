package main

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/packages"
)

// Load the real runtime API so changes to generic signatures also exercise
// the analyzer. The fixture is type-checked without executing its bad calls.
func TestAnalyzer(t *testing.T) {
	pkgs, err := packages.Load(&packages.Config{Mode: packages.LoadSyntax}, "./testdata/sample")
	require.NoError(t, err)
	require.Len(t, pkgs, 1)
	p := pkgs[0]
	require.Empty(t, p.Errors)
	var messages []string
	pass := &analysis.Pass{
		Analyzer: analyzer, Fset: p.Fset, Files: p.Syntax, Pkg: p.Types, TypesInfo: p.TypesInfo,
		Report: func(d analysis.Diagnostic) { messages = append(messages, d.Message) },
	}
	_, err = analyzer.Run(pass)
	require.NoError(t, err)
	require.Len(t, messages, 8)
	require.Equal(t, []string{
		"missing resolver for Root.user",
		"duplicate resolver for Root.user",
		"unknown Query field \"another\"",
		"Root.user.id (ID!) expects string, got int",
		"Root.user result (User) expects *user, got user",
		"Query.count.limit (Int) expects *int, got int",
		"Query.count result (Int!) expects int, got string",
	}, messages[:7])
	require.Contains(t, messages[7], "invalid GraphQL schema")
}
