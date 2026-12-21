package embedded

import "github.com/99designs/gqlgen/graphql"

type User struct {
	ID      string
	Name    *string
	Friends []User
}

type Filter struct {
	Limit  int
	Active graphql.Omittable[*bool]
	Tags   []*string
}

type correctUser struct {
	ID, Name string
	Email    *string
	Friends  []*correctUser
}

type correctFilter struct {
	Limit  *int
	Active graphql.Omittable[*bool]
	Tags   []string
}
