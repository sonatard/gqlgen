package embedded

import (
	"context"
	rt "github.com/99designs/gqlgen/graphql/runtime"
)

func bad() {
	rt.MustNewExecutableSchema(sdl,
		rt.Object[User]("User"),
		rt.Input[Filter]("Filter"),
		rt.Computed("User", "label", func(context.Context, *User) (string, error) { return "", nil }),
		rt.Query("user", func(context.Context, struct{ Filter Filter }) (*User, error) { return nil, nil }),
	)
}

func good() {
	rt.MustNewExecutableSchema(sdl,
		rt.Object[correctUser]("User"),
		rt.Input[correctFilter]("Filter"),
		rt.Computed("User", "label", func(context.Context, *correctUser) (string, error) { return "", nil }),
		rt.Query("user", func(context.Context, struct{ Filter correctFilter }) (*correctUser, error) { return nil, nil }),
	)
}

func dynamic(sdl string) {
	rt.MustNewExecutableSchema(sdl)
	changed = sdl
	rt.MustNewExecutableSchema(changed)
}

func missingRoot() {
	rt.MustNewExecutableSchema(sdl)
}

func ambiguous() {
	type duplicate struct{ ID, Id string }
	rt.MustNewExecutableSchema("type Query { ping: Int! } type User { id: ID! }",
		rt.Query("ping", func(context.Context, struct{}) (int, error) { return 1, nil }),
		rt.Object[duplicate]("User"))
}
