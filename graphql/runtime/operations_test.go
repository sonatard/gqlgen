package runtime_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/graphql/runtime/internal/model"
	"github.com/99designs/gqlgen/graphql/runtime/internal/operations"
)

type operationsRoot struct{ name string }

func (r *operationsRoot) Query() operations.QueryResolver       { return r }
func (r *operationsRoot) Mutation() operations.MutationResolver { return r }
func (r *operationsRoot) User(_ context.Context, id string) (*model.User, error) {
	if id == "missing" {
		return nil, nil
	}
	return &model.User{ID: id, Name: r.name}, nil
}

func (r *operationsRoot) Users(
	_ context.Context,
	prefix *string,
	limit int,
) ([]*model.User, error) {
	name := r.name
	if prefix != nil {
		name = *prefix + name
	}
	return []*model.User{{ID: strconv.Itoa(limit), Name: name}}, nil
}
func (r *operationsRoot) Count(context.Context) (int, error) { return 1, nil }

func (r *operationsRoot) UpdateUser(
	ctx context.Context,
	id string,
	patch model.Patch,
) (*model.User, error) {
	if v, set := patch.Name.ValueOK(); set {
		r.name = ""
		if v != nil {
			r.name = *v
		}
	}
	return r.User(ctx, id)
}
func (r *operationsRoot) Clear(context.Context) (bool, error) { r.name = "reset"; return true, nil }

type listArgs struct {
	Limit  int
	Prefix *string
}
type updateArgs struct {
	ID    string
	Patch model.Patch
}

func operationModes() map[string]*executor.Executor {
	r := &operationsRoot{name: "Alice"}
	es := runtime.MustNewExecutableSchema(
		operations.SDL,
		runtime.Object[model.User]("User"),
		runtime.Input[model.Patch]("Patch"),
		runtime.Subscription(
			"ticks",
			func(ctx context.Context, a struct{ Count int }) (<-chan int, error) { return r.Ticks(ctx, a.Count) },
		),
		runtime.Query(
			"count",
			func(ctx context.Context, _ struct{}) (int, error) { return r.Count(ctx) },
		),
		runtime.Query(
			"users",
			func(ctx context.Context, a listArgs) ([]*model.User, error) { return r.Users(ctx, a.Prefix, a.Limit) },
		),
		runtime.Query(
			"user",
			func(ctx context.Context, a struct{ ID string }) (*model.User, error) { return r.User(ctx, a.ID) },
		),
		runtime.Mutation(
			"clear",
			func(ctx context.Context, _ struct{}) (bool, error) { return r.Clear(ctx) },
		),
		runtime.Mutation(
			"updateUser",
			func(ctx context.Context, a updateArgs) (*model.User, error) { return r.UpdateUser(ctx, a.ID, a.Patch) },
		),
	)
	return map[string]*executor.Executor{
		"runtime": executor.New(es),
		"table": executor.New(
			operations.NewExecutableSchema(
				operations.Config{Resolvers: &operationsRoot{name: "Alice"}},
			),
		),
	}
}

const (
	multiQuery = `{ count user(id:"1"){name} users(prefix:"Hi ",limit:3){id name} }`
	update     = `mutation { updateUser(id:"1",patch:{name:"Bob"}) {id name} }`
	sequence   = `mutation {
 a:updateUser(id:"1",patch:{}){name}
 b:updateUser(id:"1",patch:{name:null}){name}
 c:updateUser(id:"1",patch:{name:"Bob"}){name}
 clear
 d:updateUser(id:"1",patch:{}){name}
}`
)

func TestOperations(t *testing.T) {
	for _, q := range []string{multiQuery, update, sequence, `{ user(id:"missing"){id} users(prefix:null){name id} }`, `{users {id name} __schema{mutationType{name}} }`} {
		m := operationModes()
		for _, e := range m {
			e.Use(extension.Introspection{})
		}
		want := request(t, m["table"], q)
		got := request(t, m["runtime"], q)
		require.Empty(t, want.Errors)
		require.Empty(t, got.Errors)
		require.Equal(t, string(want.Data), string(got.Data))
		if q == sequence {
			require.JSONEq(
				t,
				`{"a":{"name":"Alice"},"b":{"name":""},"c":{"name":"Bob"},"clear":true,"d":{"name":"reset"}}`,
				string(got.Data),
			)
		}
	}
}

func BenchmarkOperations(b *testing.B) {
	for _, tc := range []struct{ name, q string }{{"query", multiQuery}, {"mutation", update}, {"sequence", sequence}} {
		m := operationModes()
		for _, mode := range []string{"table", "runtime"} {
			b.Run(tc.name+"/mode="+mode, func(b *testing.B) {
				e := m[mode]
				b.ReportAllocs()
				for b.Loop() {
					if resp := request(b, e, tc.q); len(resp.Errors) > 0 {
						b.Fatal(resp.Errors)
					}
				}
			})
		}
	}
}

func TestArgumentIsolation(t *testing.T) {
	e := operationModes()["runtime"]
	const q = `{ a:users(prefix:"A",limit:1){name id} b:users(prefix:null){name id} c:users{ name id } }`
	for range 20 {
		resp := request(t, e, q)
		require.Empty(t, resp.Errors)
		require.JSONEq(
			t,
			`{"a":[{"name":"AAlice","id":"1"}],"b":[{"name":"Alice","id":"10"}],"c":[{"name":"Alice","id":"10"}]}`,
			string(resp.Data),
		)
	}
}

func TestInvalidOperations(t *testing.T) {
	const sdl = "type Query { count(limit: Int): Int! }"
	good := runtime.Query(
		"count",
		func(context.Context, struct{ Limit *int }) (int, error) { return 0, nil },
	)
	bad := runtime.Query(
		"count",
		func(context.Context, struct{ Limit int }) (int, error) { return 0, nil },
	)
	for _, bindings := range [][]runtime.Binding{nil, {good, good}, {bad}} {
		require.Panics(t, func() { runtime.MustNewExecutableSchema(sdl, bindings...) })
	}
}

func TestMixedInputSetters(t *testing.T) {
	const schema = `
 input Patch { id: ID!, name: String, count: Int! }
 type Query { describe(patch: Patch!): String! }`
	type patch struct {
		Count int
		Name  graphql.Omittable[*string]
		ID    string
	}
	type args struct{ Patch patch }
	es := runtime.MustNewExecutableSchema(schema,
		runtime.Input[patch]("Patch"),
		runtime.Query("describe", func(_ context.Context, a args) (string, error) {
			p := a.Patch
			name := "absent"
			if p.Name.IsSet() {
				name = "null"
				if v := p.Name.Value(); v != nil {
					name = *v
				}
			}
			return fmt.Sprintf("%s/%s/%d", p.ID, name, p.Count), nil
		}))
	resp := request(t, executor.New(es), `{
 a: describe(patch:{id:"1", name:"Alice", count:2})
 b: describe(patch:{id:"3", name:null, count:4})
 c: describe(patch:{id:"5", count:6})
 }`)
	require.Empty(t, resp.Errors)
	require.JSONEq(t, `{"a":"1/Alice/2","b":"3/null/4","c":"5/absent/6"}`, string(resp.Data))
}

func TestTypedNilRootResolver(t *testing.T) {
	var count func(context.Context, struct{}) (int, error)
	binding := runtime.Query("count", count)
	require.PanicsWithValue(t, "runtime: invalid root resolver count", func() {
		runtime.MustNewExecutableSchema("type Query { count: Int! }", binding)
	})
}

func TestRootBindingReusedAcrossSchemas(t *testing.T) {
	type args struct{ ID string }
	echo := runtime.Query("echo", func(_ context.Context, a args) (string, error) {
		return a.ID, nil
	})
	lower := executor.New(
		runtime.MustNewExecutableSchema("type Query { echo(id: ID!): String! }", echo),
	)
	upper := executor.New(
		runtime.MustNewExecutableSchema("type Query { echo(ID: ID!): String! }", echo),
	)
	require.JSONEq(t, `{"echo":"a"}`, string(request(t, lower, `{ echo(id:"a") }`).Data))
	require.JSONEq(t, `{"echo":"b"}`, string(request(t, upper, `{ echo(ID:"b") }`).Data))
}
