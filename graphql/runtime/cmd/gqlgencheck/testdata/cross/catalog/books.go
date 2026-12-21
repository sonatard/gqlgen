package catalog

import (
	"context"

	rt "github.com/99designs/gqlgen/graphql/runtime"
)

type Book struct{ Title string }
type filter struct{ Limit int }
type args struct{ Filter filter }

func Models() []rt.Binding { return []rt.Binding{rt.Object[Book]("Book"), rt.Input[filter]("Filter")} }
func Queries() []rt.Binding {
	return []rt.Binding{rt.Query("books", func(context.Context, args) ([]*Book, error) { return nil, nil })}
}

type Dynamic struct{ List []rt.Binding }

func (d Dynamic) Models() []rt.Binding { return d.List }
