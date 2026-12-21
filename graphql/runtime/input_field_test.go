package runtime_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime"
)

func TestInputField(t *testing.T) {
	type form struct {
		Label  string
		Count  graphql.Omittable[*int]
		Stored string
	}
	const sdl = "input Form { label: String!, count: Int, message: String } type Query { echo(input: Form!): String! }"
	input := runtime.Input[form]("Form")
	setter := runtime.InputField("Form", "message", func(_ context.Context, f *form, v *string) error {
		f.Stored = "null"
		if v != nil {
			f.Stored = *v
		}
		return nil
	})
	query := runtime.Query("echo", func(_ context.Context, a struct{ Input form }) (string, error) {
		f := a.Input
		if f.Count.IsSet() {
			return f.Label + ":" + f.Stored, nil
		}
		return f.Stored, nil
	})
	schema := runtime.MustNewExecutableSchema(sdl, setter, input, query)
	resp := request(t, executor.New(schema), `{a:echo(input:{label:"x",count:null,message:"hello"}) b:echo(input:{label:"y",message:null}) c:echo(input:{label:"z"})}`)
	require.Empty(t, resp.Errors)
	require.JSONEq(t, `{"a":"x:hello","b":"null","c":""}`, string(resp.Data))
	for name, bindings := range map[string][]runtime.Binding{
		"missing input": {setter, query},
		"duplicate":     {input, setter, setter, query},
		"unknown":       {input, runtime.InputField("Form", "unknown", func(context.Context, *form, string) error { return nil }), query},
		"parent":        {input, runtime.InputField("Form", "message", func(context.Context, *int, *string) error { return nil }), query},
		"value":         {input, runtime.InputField("Form", "message", func(context.Context, *form, string) error { return nil }), query},
		"nil":           {input, runtime.InputField[form, *string]("Form", "message", nil), query},
	} {
		t.Run(name, func(t *testing.T) { require.Panics(t, func() { runtime.MustNewExecutableSchema(sdl, bindings...) }) })
	}
}
