package groups

import (
	"context"

	"github.com/99designs/gqlgen/graphql/runtime"
)

type resolver struct{}

func (resolver) Count(context.Context, struct{}) (int, error) { return 1, nil }
func queries(r resolver) []runtime.Binding {
	return []runtime.Binding{runtime.Query("count", r.Count)}
}
