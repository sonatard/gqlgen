package scalarchecks

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

type blob []byte

func Cast() runtime.Binding {
	return runtime.ScalarVariant("ID", graphql.MarshalID, graphql.UnmarshalID)
}

func Mapped() runtime.Binding {
	return runtime.EnumValues("State", graphql.MarshalString, graphql.UnmarshalString,
		map[string]int{"ON": 1, "OFF": 2})
}

func marshal[T any](T) graphql.Marshaler { return graphql.Null }
func unmarshal[T any](any) (T, error)    { var zero T; return zero, nil }

const schema = "scalar Blob type Query { echo(value: Blob): Blob }"

func Valid() {
	runtime.MustNewExecutableSchema(schema,
		runtime.ScalarFunc("Blob", marshal[blob], unmarshal[blob]),
		runtime.ScalarFunc[string]("ID", marshal[string], unmarshal[string]),
		runtime.Query("echo", func(_ context.Context, a struct{ Value blob }) (blob, error) { return a.Value, nil }))
}

func ValidMap() {
	runtime.MustNewExecutableSchema("scalar JSON type Query { data: JSON }",
		runtime.ScalarFunc("JSON", marshal[map[string]any], unmarshal[map[string]any]),
		runtime.Query("data", func(context.Context, struct{}) (map[string]any, error) { return nil, nil }))
}

func Missing() {
	runtime.MustNewExecutableSchema(schema,
		runtime.ScalarFunc("Blob", marshal[blob], unmarshal[blob]))
}

func InvalidBuiltin() {
	runtime.MustNewExecutableSchema("type Query { x: Int! }",
		runtime.ScalarFunc("Int", marshal[string], unmarshal[string]),
		runtime.Query("x", func(context.Context, struct{}) (int, error) { return 0, nil }))
}

func InvalidPointer() {
	runtime.MustNewExecutableSchema(schema,
		runtime.ScalarFunc("Blob", marshal[*blob], unmarshal[*blob]),
		runtime.Query("echo", func(context.Context, struct{ Value **blob }) (**blob, error) { return nil, nil }))
}

func NilCodec() {
	runtime.MustNewExecutableSchema(schema,
		runtime.ScalarFunc[blob]("Blob", nil, unmarshal[blob]),
		runtime.Query("echo", func(context.Context, struct{ Value blob }) (blob, error) { return nil, nil }))
}

func ValidMapInput() {
	type args struct{ Required, Optional map[string]any }
	runtime.MustNewExecutableSchema("input Data { value: String } type Query { echo(required: Data!, optional: Data): String! }",
		runtime.Input[map[string]any]("Data"),
		runtime.Query("echo", func(context.Context, args) (string, error) { return "", nil }))
}

func DiscoveryBindings() []runtime.Binding {
	return []runtime.Binding{
		runtime.EventStream[int]("ticks"),
		runtime.Getter("Item", "name", "GetName", "HasName"),
		runtime.PointerScalar("Blob", marshal[*blob], unmarshal[*blob]),
	}
}
