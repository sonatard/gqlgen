package runtime

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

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
			return nil, errors.New("wrong ID")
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
		run(
			b,
			func(ctx context.Context, _ *execution, _ any, _ int, m map[string]any) (any, error) {
				return fn(ctx, args{ID: m["id"].(string), Input: m["input"].(*input)})
			},
		)
	})
	b.Run("runtime", func(b *testing.B) {
		decoder := newArgumentDecoder(reflect.TypeFor[args](), []string{"id", "input"})
		run(b, argumentResolver(fn).resolve(decoder))
	})
}

func TestArgumentResolverClearsOmittedFields(t *testing.T) {
	type args struct{ Limit *int }
	decoder := newArgumentDecoder(reflect.TypeFor[args](), []string{"limit"})
	call := argumentResolver(func(_ context.Context, a args) (*int, error) {
		return a.Limit, nil
	}).resolve(decoder)
	limit := 42
	for _, want := range []*int{&limit, nil} {
		values := map[string]any{}
		if want != nil {
			values["limit"] = want
		}
		got, err := call(t.Context(), nil, nil, 0, values)
		if err != nil || got != want {
			t.Fatalf("got (%v, %v), want (%v, nil)", got, err, want)
		}
	}
}

func TestArgumentDecoderMixedFields(t *testing.T) {
	type status string
	type args struct {
		S      string
		I      int
		B      bool
		F      float64
		PS     *string
		PI     *int
		PB     *bool
		PF     *float64
		Status status
		List   []int
	}
	typ := reflect.TypeFor[args]()
	keys := make([]string, typ.NumField())
	for i := range keys {
		keys[i] = typ.Field(i).Name
	}
	d := newArgumentDecoder(typ, keys)
	for i := range 16 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			s, b, f := strconv.Itoa(i), true, float64(i)
			want := args{s, i, b, f, &s, &i, &b, &f, "ok", []int{i}}
			m := map[string]any{}
			for j, k := range keys {
				m[k] = reflect.ValueOf(want).Field(j).Interface()
			}
			for range 100 {
				require.Equal(t, want, decodeArguments[args](d, m))
				require.Equal(
					t,
					args{},
					decodeArguments[args](d, map[string]any{"PS": (*string)(nil), "I": nil}),
				)
			}
		})
	}
}
