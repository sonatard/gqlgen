package groups

import (
	"slices"

	"github.com/99designs/gqlgen/graphql"
	rt "github.com/99designs/gqlgen/graphql/runtime"
)

func duplicate(r resolver) graphql.ExecutableSchema {
	bindings := slices.Concat(queries(r), []rt.Binding{}, queries(r))
	return rt.MustNewExecutableSchema("type Query { count:Int! }", bindings...)
}
func missing(r resolver) graphql.ExecutableSchema {
	return rt.MustNewExecutableSchema("type Query { count:Int! total:Int! }", queries(r)...)
}
func mismatch(r resolver) graphql.ExecutableSchema {
	return rt.MustNewExecutableSchema("type Query { count:String! }", queries(r)...)
}
func dynamic(r resolver, change func([]rt.Binding)) graphql.ExecutableSchema {
	bindings := queries(r)
	change(bindings)
	return rt.MustNewExecutableSchema("type Query { other:Int! }", bindings...)
}

func withAlias(bindings []rt.Binding) []rt.Binding {
	return []rt.Binding{}
}

func alias(r resolver) graphql.ExecutableSchema {
	bindings := queries(r)
	bindings = append(bindings, withAlias(bindings)...)
	return rt.MustNewExecutableSchema("type Query { other:Int! }", bindings...)
}
