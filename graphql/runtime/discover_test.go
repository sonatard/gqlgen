package runtime_test

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/batchglobal/table"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/noquery/functions"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/runtime"
)

func TestDiscoverBatch(t *testing.T) {
	const sdl = `directive @goField(batch:Boolean) on FIELD_DEFINITION
 type Query{users:[User!]!}
 type User{id:ID! name:String! posts:[Post!]! @goField(batch:true)}
 type Post{id:ID! title:String! author:Author! @goField(batch:true)}
 type Author{id:ID!}`
	want := request(t, executor.New(table.NewSchema()), batchQuery)
	got := request(
		t,
		executor.New(runtime.MustNewExecutableSchema(sdl, runtime.Resolvers(table.Resolver{}))),
		batchQuery,
	)
	require.Equal(t, want.Errors, got.Errors)
	require.Equal(t, string(want.Data), string(got.Data))
}

func TestDiscoverOverride(t *testing.T) {
	const sdl = "type Query {users:String!}"
	override := runtime.Query(
		"users",
		runtime.NoArgs(func(context.Context) (string, error) { return "explicit", nil }),
	)
	for _, bindings := range [][]runtime.Binding{{override, runtime.Resolvers(root{})}, {runtime.Resolvers(root{}), override}} {
		es := runtime.MustNewExecutableSchema(sdl, bindings...)
		require.JSONEq(
			t,
			`{"users":"explicit"}`,
			string(request(t, executor.New(es), "{users}").Data),
		)
	}
	require.PanicsWithValue(
		t,
		"runtime: register Query resolver for a\nregister Query resolver for b",
		func() { runtime.MustNewExecutableSchema("type Query{a:String b:Int}", runtime.Resolvers(root{})) },
	)
}

type (
	automaticRoot  struct{}
	automaticQuery interface {
		Item(context.Context, string) (*automaticItem, error)
	}
	automaticItem struct{ ID string }
)

func (automaticRoot) Query() automaticQuery { return automaticRoot{} }
func (automaticRoot) Item(_ context.Context, id string) (*automaticItem, error) {
	return &automaticItem{ID: id}, nil
}

func (i *automaticItem) Label(ctx context.Context, suffix *string) (string, error) {
	if suffix == nil {
		return i.ID, ctx.Err()
	}
	return i.ID + *suffix, ctx.Err()
}

func TestDiscoverDirective(t *testing.T) {
	const sdl = `directive @goField(type:String) on FIELD_DEFINITION
 directive @mark(value:String) on OBJECT | ARGUMENT_DEFINITION
 type Query @mark(value:null){item(id:String!="a" @mark(value:"b")):Item!}
 type Item{id:ID! @goField(type:"other.ID") label(suffix:String):String!}`
	dirs := struct {
		Mark func(context.Context, any, graphql.Resolver, *string) (any, error)
	}{
		Mark: func(ctx context.Context, _ any, next graphql.Resolver, value *string) (any, error) {
			if value == nil {
				return nil, errors.New("unexpected root directive")
			}
			v, err := next(ctx)
			if err != nil {
				return nil, err
			}
			return v.(string) + *value, nil
		},
	}
	e := executor.New(
		runtime.MustNewExecutableSchema(
			sdl,
			runtime.Resolvers(automaticRoot{}),
			runtime.Directives(dirs),
		),
	)
	got := request(t, e, `{item{id label(suffix:"!") bare:label}}`)
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"item":{"id":"ab","label":"ab!","bare":"ab"}}`, string(got.Data))
}

func TestDiscoverTypeErrors(t *testing.T) {
	require.PanicsWithValue(
		t,
		"runtime: Query.item: incompatible resolver result *runtime_test.automaticItem\nregister Query resolver for item",
		func() {
			runtime.MustNewExecutableSchema(
				"type Query{item(id:String!):String!}",
				runtime.Resolvers(automaticRoot{}),
			)
		},
	)
}

type ambiguousRoot struct{}

func (ambiguousRoot) Query() ambiguousRoot               { return ambiguousRoot{} }
func (ambiguousRoot) ID(context.Context) (string, error) { return "", nil }
func (ambiguousRoot) Id(context.Context) (string, error) { return "", nil }

func TestDiscoverAmbiguity(t *testing.T) {
	require.PanicsWithValue(t, "runtime: Query: ambiguous resolver id", func() {
		runtime.MustNewExecutableSchema(
			"type Query{id:String!}",
			runtime.Resolvers(ambiguousRoot{}),
		)
	})
}

func TestDiscoverGeneratedErrors(t *testing.T) {
	generated := functions.NewSchema()
	inferred := runtime.MustLinkSchema(generated.Schema(), runtime.Resolvers(functions.Resolver{}))
	for _, fail := range []bool{false, true} {
		run := func(es graphql.ExecutableSchema) *graphql.Response {
			e := executor.New(es)
			if fail {
				e.AroundFields(
					func(context.Context, graphql.Resolver) (any, error) { return nil, errors.New("denied") },
				)
			}
			return request(t, e, "mutation{ping}")
		}
		want, got := run(generated), run(inferred)
		require.Equal(t, want.Data, got.Data)
		require.Equal(t, want.Errors.Error(), got.Errors.Error())
	}
}

type embeddedDiscovery struct{ ambiguousRoot }

func (embeddedDiscovery) Query() embeddedDiscovery                          { return embeddedDiscovery{} }
func (embeddedDiscovery) Echo(_ context.Context, id string) (string, error) { return id, nil }
func (embeddedDiscovery) Number(context.Context) (int, error)               { return 42, nil }

func TestDiscoveryEmbeddedMethods(t *testing.T) {
	const sdl = "type Query{echo(id:ID!):ID!}"
	es := runtime.MustNewExecutableSchema(sdl, runtime.Resolvers(embeddedDiscovery{}))
	require.JSONEq(t, `{"echo":"a"}`, string(request(t, executor.New(es), `{echo(id:"a")}`).Data))
	require.PanicsWithValue(
		t,
		"runtime: Query.number: incompatible resolver result int for ID; use one Go type per scalar or adapt the resolver\nregister Query resolver for number",
		func() {
			runtime.MustNewExecutableSchema(
				"type Query{echo(id:ID!):ID! number:ID!}",
				runtime.Resolvers(embeddedDiscovery{}),
			)
		},
	)
}

func TestDiscoveryMissingDirective(t *testing.T) {
	const sdl = `directive @check(value:Int!) on FIELD_DEFINITION
 type Query{echo(id:ID!):ID! @check(value:1)}`
	for _, dirs := range []any{struct{}{}, struct {
		Check func(context.Context, any, graphql.Resolver, int) (any, error)
	}{}} {
		es := runtime.MustNewExecutableSchema(
			sdl,
			runtime.Resolvers(embeddedDiscovery{}),
			runtime.Directives(dirs),
		)
		got := request(t, executor.New(es), `{echo(id:"a")}`)
		require.Len(t, got.Errors, 1)
		require.Equal(t, "directive check is not implemented", got.Errors[0].Message)
	}
}

func TestDiscoveryArgumentIsolation(t *testing.T) {
	const sdl = `directive @check(value:String!) on FIELD_DEFINITION
 type Query{echo(id:ID!):ID! @check(value:"checked")}`
	var e *executor.Executor
	dirs := struct {
		Check func(context.Context, any, graphql.Resolver, string) (any, error)
	}{
		Check: func(ctx context.Context, _ any, next graphql.Resolver, value string) (any, error) {
			id := graphql.GetFieldContext(ctx).Args["id"]
			if id == "panic" {
				panic("intentional")
			}
			if id == "outer" {
				inner := request(t, e, `{echo(id:"inner")}`)
				if string(inner.Data) != `{"echo":"inner"}` {
					return nil, errors.New("bad nested result")
				}
			}
			v, err := next(ctx)
			if value != "checked" || v != id {
				return nil, errors.New("argument changed")
			}
			return v, err
		},
	}
	e = executor.New(
		runtime.MustNewExecutableSchema(
			sdl,
			runtime.Resolvers(embeddedDiscovery{}),
			runtime.Directives(dirs),
		),
	)
	e.SetRecoverFunc(func(context.Context, any) error { return errors.New("recovered") })
	require.NotEmpty(t, request(t, e, `{echo(id:"panic")}`).Errors)
	require.JSONEq(t, `{"echo":"outer"}`, string(request(t, e, `{echo(id:"outer")}`).Data))
	for i := range 16 {
		id := strconv.Itoa(i)
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			require.JSONEq(
				t,
				`{"echo":"`+id+`"}`,
				string(request(t, e, `{echo(id:"`+id+`")}`).Data),
			)
		})
	}
}
