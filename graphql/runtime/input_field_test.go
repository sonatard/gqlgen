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
	setter := runtime.InputField(
		"Form",
		"message",
		func(_ context.Context, f *form, v *string) error {
			f.Stored = "null"
			if v != nil {
				f.Stored = *v
			}
			return nil
		},
	)
	query := runtime.Query("echo", func(_ context.Context, a struct{ Input form }) (string, error) {
		f := a.Input
		if f.Count.IsSet() {
			return f.Label + ":" + f.Stored, nil
		}
		return f.Stored, nil
	})
	schema := runtime.MustNewExecutableSchema(sdl, setter, input, query)
	resp := request(
		t,
		executor.New(schema),
		`{a:echo(input:{label:"x",count:null,message:"hello"}) b:echo(input:{label:"y",message:null}) c:echo(input:{label:"z"})}`,
	)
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
		t.Run(
			name,
			func(t *testing.T) { require.Panics(t, func() { runtime.MustNewExecutableSchema(sdl, bindings...) }) },
		)
	}
}

func TestOmittableScalarSetters(t *testing.T) {
	type patch struct {
		ID     graphql.Omittable[*string]
		Label  graphql.Omittable[*string]
		Count  graphql.Omittable[*int]
		Price  graphql.Omittable[*float64]
		Active graphql.Omittable[*bool]
	}
	const sdl = `input Patch { id: ID label: String count: Int price: Float active: Boolean }
type Query { check(input: Patch!): Boolean! }`
	schema := runtime.MustNewExecutableSchema(sdl, runtime.Input[patch]("Patch"),
		runtime.Query("check", func(_ context.Context, a struct{ Input patch }) (bool, error) {
			p := a.Input
			return p.ID.Value() != nil && *p.ID.Value() == "a" &&
				!p.Label.IsSet() && p.Count.IsSet() && p.Count.Value() == nil &&
				p.Price.Value() != nil && *p.Price.Value() == 1.25 &&
				p.Active.Value() != nil && !*p.Active.Value(), nil
		}))
	resp := request(
		t,
		executor.New(schema),
		`{check(input:{id:"a",count:null,price:1.25,active:false})}`,
	)
	require.Empty(t, resp.Errors)
	require.JSONEq(t, `{"check":true}`, string(resp.Data))
	type wrong struct{ Active graphql.Omittable[*int] }
	// Pass the model dynamically to exercise startup validation.
	check := func(input runtime.Binding) {
		runtime.MustNewExecutableSchema(
			"input Patch { active: Boolean } type Query { check: Boolean! }",
			input,
			runtime.Query(
				"check",
				runtime.NoArgs(func(context.Context) (bool, error) { return true, nil }),
			),
		)
	}
	require.PanicsWithValue(t, "runtime: invalid input field Patch.active", func() {
		check(runtime.Input[wrong]("Patch"))
	})
}
