package runtime

import (
	"context"
	"testing"

	"github.com/99designs/gqlgen/graphql/tableimpl"
)

func BenchmarkArgumentResolver(b *testing.B) {
	type input struct{ Name string }
	type args struct {
		ID    string
		Input *input
	}
	fn := func(_ context.Context, a args) (*input, error) {
		if a.ID != "1" {
			b.Fatal("wrong ID")
		}
		return a.Input, nil
	}
	values := map[string]any{"id": "1", "input": &input{Name: "test"}}
	run := func(b *testing.B, call tableimpl.Resolve[*execution]) {
		ctx := context.Background()
		b.ReportAllocs()
		for b.Loop() {
			got, err := call(ctx, nil, nil, 0, values)
			if err != nil || got != values["input"] {
				b.Fatal(got, err)
			}
		}
	}
	b.Run("direct", func(b *testing.B) {
		run(b, func(ctx context.Context, _ *execution, _ any, _ int, m map[string]any) (any, error) {
			return fn(ctx, args{ID: m["id"].(string), Input: m["input"].(*input)})
		})
	})
	b.Run("runtime", func(b *testing.B) { run(b, argumentResolver([]string{"id", "input"}, fn)) })
}
