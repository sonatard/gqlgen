package external

import (
	"slices"

	"github.com/99designs/gqlgen/graphql"
	rt "github.com/99designs/gqlgen/graphql/runtime"
)

func models() []rt.Binding {
	return []rt.Binding{rt.Object[Book]("Book"), rt.Input[Filter]("Filter")}
}

func queries() []rt.Binding {
	return []rt.Binding{rt.Query("books", books)}
}

func Split(sdl string) graphql.ExecutableSchema {
	var bindings []rt.Binding
	bindings = append(bindings, models()...)
	bindings = append(bindings, queries()...)
	return rt.MustNewExecutableSchema(sdl, bindings...)
}

func Conditional(sdl string, enabled bool) graphql.ExecutableSchema {
	bindings := models()
	if enabled {
		bindings = append(bindings, queries()...)
	}
	return rt.MustNewExecutableSchema(sdl, bindings...)
}

func DynamicConcat(sdl string, groups [][]rt.Binding) graphql.ExecutableSchema {
	return rt.MustNewExecutableSchema(sdl, slices.Concat(groups...)...)
}
