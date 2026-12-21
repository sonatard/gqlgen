package setters

import (
	"context"

	"github.com/99designs/gqlgen/graphql/runtime"
)

type Form struct{}

const schema = "input Form { text: String } type Query { echo: String! }"

func echo(context.Context, struct{}) (string, error) { return "", nil }
func init() {
	runtime.MustNewExecutableSchema(schema, runtime.Input[Form]("Form"), runtime.InputField("Form", "text", func(context.Context, *Form, *string) error { return nil }), runtime.Query("echo", echo))
	runtime.MustNewExecutableSchema(schema, runtime.Input[Form]("Form"), runtime.InputField("Form", "text", func(context.Context, *Form, string) error { return nil }), runtime.Query("echo", echo))
}
