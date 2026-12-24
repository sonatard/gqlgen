package runtime

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEntityBatchPreservesRepresentationOrder(t *testing.T) {
	batch := func(name string) multiResolver {
		return func(_ context.Context, _ *execution, reps []map[string]any, indices []int, out []any) error {
			for _, i := range indices {
				out[i] = name + reps[i]["id"].(string)
			}
			return nil
		}
	}
	multi := map[string]multiResolver{"User": batch("User"), "Post": batch("Post")}
	reps := []map[string]any{
		{"__typename": "User", "id": "1"},
		{"__typename": "User", "id": "2"},
		{"__typename": "Post", "id": "3"},
		{"__typename": "User", "id": "4"},
	}
	want := []any{"User1", "User2", "Post3", "User4"}
	for n := 0; n <= len(reps); n++ {
		require.Equal(t, want[:n], resolveEntities(t.Context(), nil, nil, multi, reps[:n]))
	}
}
