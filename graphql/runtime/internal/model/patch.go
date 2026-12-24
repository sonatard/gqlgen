package model

import "github.com/99designs/gqlgen/graphql"

type Patch struct {
	Name graphql.Omittable[*string]
}
