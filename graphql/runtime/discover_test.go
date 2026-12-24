package runtime_test

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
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

type (
	nestedBatchRoot struct{ calls atomic.Int32 }
	nestedBatchItem struct{ ID string }
)

func (r *nestedBatchRoot) Query() interface {
	Items(context.Context) ([]*nestedBatchItem, error)
} {
	return r
}

func (r *nestedBatchRoot) Item() interface {
	Friend(context.Context, []*nestedBatchItem) ([]*nestedBatchItem, error)
} {
	return r
}

func (*nestedBatchRoot) Items(context.Context) ([]*nestedBatchItem, error) {
	return []*nestedBatchItem{{"a"}, {"b"}}, nil
}

func (r *nestedBatchRoot) Friend(
	_ context.Context,
	items []*nestedBatchItem,
) ([]*nestedBatchItem, error) {
	r.calls.Add(1)
	return items, nil
}

func TestNestedDiscoveryBatch(t *testing.T) {
	r := new(nestedBatchRoot)
	e := runtime.MustNewExecutableSchema(
		"type Query{items:[Item!]!} type Item{id:ID! friend:Item}",
		runtime.Resolvers(r),
	)
	got := request(t, executor.New(e), "{items{friend{friend{id}}}}")
	require.Empty(t, got.Errors)
	require.JSONEq(
		t,
		`{"items":[{"friend":{"friend":{"id":"a"}}},{"friend":{"friend":{"id":"b"}}}]}`,
		string(got.Data),
	)
	require.Equal(t, int32(2), r.calls.Load())
}

type uploadRoot struct{}

func (r uploadRoot) Query() uploadRoot { return r }
func (uploadRoot) Count(_ context.Context, files []*graphql.Upload) (int, error) {
	return len(files), nil
}

func TestDiscoveryUploadPointers(t *testing.T) {
	e := runtime.MustNewExecutableSchema(
		"scalar Upload type Query{count(files:[Upload!]!):Int!}",
		runtime.ScalarFunc("Upload", graphql.MarshalUpload, graphql.UnmarshalUpload),
		runtime.Resolvers(uploadRoot{}),
	)
	got := request(t, executor.New(e), "{count(files:[])}")
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"count":0}`, string(got.Data))
}

type (
	promotedFields struct{ Label string }
	promotedItem   struct{ *promotedFields }
	promotedRoot   struct{ empty bool }
)

func (r promotedRoot) Query() promotedRoot { return r }
func (r promotedRoot) Item(context.Context) (*promotedItem, error) {
	if r.empty {
		return &promotedItem{}, nil
	}
	return &promotedItem{&promotedFields{"ok"}}, nil
}

func TestDiscoveryPromoted(t *testing.T) {
	e := runtime.MustNewExecutableSchema(
		"type Query{item:Item!} type Item{label:String!}",
		runtime.FieldName("Item", "label", "Label"),
		runtime.Resolvers(promotedRoot{}),
	)
	got := request(t, executor.New(e), "{item{label}}")
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"item":{"label":"ok"}}`, string(got.Data))
}

type contextNumber int

func (n *contextNumber) UnmarshalGQLContext(ctx context.Context, v any) error {
	i, err := graphql.UnmarshalInt(v)
	*n = contextNumber(i + 1)
	return err
}

type numberRoot struct{}

func (r numberRoot) Query() numberRoot                                    { return r }
func (numberRoot) Number(_ context.Context, n contextNumber) (int, error) { return int(n), nil }
func TestDiscoveryContextInput(t *testing.T) {
	e := runtime.MustNewExecutableSchema(
		"type Query{number(n:Int!):Int!}",
		runtime.Resolvers(numberRoot{}),
	)
	got := request(t, executor.New(e), "{number(n:1)}")
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"number":2}`, string(got.Data))
}

type operationRoot struct{ promotedRoot }

func (r operationRoot) Mutation() operationRoot            { return r }
func (r operationRoot) Subscription() operationRoot        { return r }
func (operationRoot) Ping(context.Context) (string, error) { return "pong", nil }
func (operationRoot) Events(context.Context) (<-chan string, error) {
	ch := make(chan string, 1)
	ch <- "first"
	close(ch)
	return ch, nil
}

func TestDiscoveryNestedOperations(t *testing.T) {
	e := runtime.MustNewExecutableSchema(
		"type Query{item:Item!} type Item{mutation:Mutation! subscription:Subscription!} type Mutation{ping:String!} type Subscription{events:String!}",
		runtime.Resolvers(operationRoot{}),
		runtime.Stream[string]("events"),
	)
	got := request(t, executor.New(e), "{item{mutation{ping} subscription{events}}}")
	require.Empty(t, got.Errors)
	require.JSONEq(
		t,
		`{"item":{"mutation":{"ping":"pong"},"subscription":{"events":"first"}}}`,
		string(got.Data),
	)
}

type int32Root struct{}

func (r int32Root) Query() int32Root                             { return r }
func (int32Root) Echo(_ context.Context, n int32) (int32, error) { return n, nil }
func TestDiscoveryInt32(t *testing.T) {
	e := runtime.MustNewExecutableSchema(
		"type Query{echo(n:Int!):Int!}",
		runtime.Resolvers(int32Root{}),
		runtime.ScalarFunc("Int", graphql.MarshalInt32, graphql.UnmarshalInt32),
	)
	got := request(t, executor.New(e), "{echo(n:32)}")
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"echo":32}`, string(got.Data))
}

type mapRoot struct{}

func (r mapRoot) Query() mapRoot { return r }
func (mapRoot) Item(context.Context) (map[string]any, error) {
	return map[string]any{"count": 3, "active": true}, nil
}

func TestDiscoveryMap(t *testing.T) {
	e := runtime.MustNewExecutableSchema(
		"type Query{item:Item!} type Item{count:Int! active:Boolean name:String}",
		runtime.MapObject[map[string]any]("Item"),
		runtime.Resolvers(mapRoot{}),
	)
	got := request(t, executor.New(e), "{item{count active name}}")
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"item":{"count":3,"active":true,"name":null}}`, string(got.Data))
}

type getterItem struct{ present bool }

func (i *getterItem) HasName() bool { return i.present }
func (i *getterItem) GetName() string {
	if !i.present {
		panic("absent getter called")
	}
	return ""
}

type getterRoot struct{}

func (r getterRoot) Query() getterRoot { return r }
func (getterRoot) Items(context.Context) ([]*getterItem, error) {
	return []*getterItem{{}, {present: true}}, nil
}

func TestDiscoveryGetter(t *testing.T) {
	const sdl = `directive @goField(autoBindGetterHaser:Boolean) on FIELD_DEFINITION
 type Query { items:[Item!]! }
 type Item { name:String @goField(autoBindGetterHaser:true) }`
	e := runtime.MustNewExecutableSchema(
		sdl,
		runtime.Resolvers(getterRoot{}),
		runtime.Getter("Item", "name", "GetName", "HasName"),
	)
	got := request(t, executor.New(e), "{items{name}}")
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"items":[{"name":null},{"name":""}]}`, string(got.Data))
}

type (
	eventRoot struct{}
	eventKey  struct{}
)

func (r eventRoot) Subscription() eventRoot { return r }
func (eventRoot) Ticks(ctx context.Context, count int) (<-chan graphql.Event[int], error) {
	ch := make(chan graphql.Event[int], 1)
	ch <- graphql.Event[int]{Context: context.WithValue(ctx, eventKey{}, count), Value: count}
	close(ch)
	return ch, nil
}

func TestDiscoveryEvent(t *testing.T) {
	const sdl = `directive @subscriptionContext on FIELD_DEFINITION
 type Subscription{ticks(count:Int!):Int! @subscriptionContext}`
	e := executor.New(
		runtime.MustNewExecutableSchema(
			sdl,
			runtime.Resolvers(eventRoot{}),
			runtime.EventStream[int]("ticks"),
		),
	)
	var seen any
	e.AroundResponses(func(ctx context.Context, next graphql.ResponseHandler) *graphql.Response {
		seen = ctx.Value(eventKey{})
		return next(ctx)
	})
	next, ctx := subscribe(t, e, 7)
	got := next(ctx)
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"n":7}`, string(got.Data))
	require.Equal(t, 7, seen)
}

type (
	pointerFlag struct{ value bool }
	pointerRoot struct{}
)

func (r pointerRoot) Query() pointerRoot                                         { return r }
func (pointerRoot) Flag(_ context.Context, v *pointerFlag) (*pointerFlag, error) { return v, nil }

func TestDiscoveryPointerCodec(t *testing.T) {
	flag := &pointerFlag{true}
	e := runtime.MustNewExecutableSchema(
		"scalar Flag type Query{flag(v:Flag!):Flag}",
		runtime.Resolvers(pointerRoot{}),
		runtime.PointerScalar("Flag", func(p *pointerFlag) graphql.Marshaler {
			if p != flag {
				panic("pointer identity lost")
			}
			return graphql.MarshalBoolean(p.value)
		}, func(any) (*pointerFlag, error) { return flag, nil }),
	)
	got := request(t, executor.New(e), "{flag(v:true)}")
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"flag":true}`, string(got.Data))
}

type (
	abstractBatchNode interface{ GetID() string }
	abstractBatchA    struct{ ID string }
	abstractBatchB    struct{ ID string }
)

func (a *abstractBatchA) GetID() string { return a.ID }
func (b *abstractBatchB) GetID() string { return b.ID }

type (
	abstractBatchItem struct{ ID string }
	abstractBatchRoot struct {
		nodes []abstractBatchNode
		err   error
		calls *atomic.Int32
	}
)

type (
	abstractBatchItemR struct{ abstractBatchRoot }
	abstractBatchAR    struct{ calls *atomic.Int32 }
	abstractBatchBR    struct{ calls *atomic.Int32 }
)

func (r abstractBatchRoot) Query() abstractBatchRoot { return r }
func (r abstractBatchRoot) Items(context.Context) ([]*abstractBatchItem, error) {
	return []*abstractBatchItem{{"1"}, {"2"}, {"3"}}, nil
}
func (r abstractBatchRoot) Item() abstractBatchItemR { return abstractBatchItemR{r} }
func (r abstractBatchRoot) A() abstractBatchAR       { return abstractBatchAR{r.calls} }
func (r abstractBatchRoot) B() abstractBatchBR       { return abstractBatchBR{r.calls} }

func (r abstractBatchItemR) Node(
	_ context.Context,
	_ []*abstractBatchItem,
) ([]abstractBatchNode, error) {
	return r.nodes, r.err
}

func (r abstractBatchAR) Label(_ context.Context, in []*abstractBatchA) ([]string, error) {
	r.calls.Add(1)
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = "A" + v.ID
	}
	return out, nil
}

func (r abstractBatchBR) Label(_ context.Context, in []*abstractBatchB) ([]string, error) {
	r.calls.Add(1)
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = "B" + v.ID
	}
	return out, nil
}

func TestDiscoveryAbstractBatch(t *testing.T) {
	a, b := &abstractBatchA{"a"}, &abstractBatchB{"b"}
	const nodeA = `{"node":{"id":"a","label":"Aa"}}`
	const nodeB = `{"node":{"id":"b","label":"Bb"}}`
	const missing = `{"node":null}`
	for _, tc := range []struct {
		nodes []abstractBatchNode
		err   error
		want  string
		calls int32
	}{
		{[]abstractBatchNode{a, b, a}, nil, nodeA + "," + nodeB + "," + nodeA, 3},
		{[]abstractBatchNode{b, a, b}, nil, nodeB + "," + nodeA + "," + nodeB, 3},
		{[]abstractBatchNode{nil, a, a}, nil, missing + "," + nodeA + "," + nodeA, 2},
		{[]abstractBatchNode{b, a, a}, graphql.BatchErrorList{errors.New("bad node"), nil, nil}, missing + "," + nodeA + "," + nodeA, 2},
		{[]abstractBatchNode{a, a, a}, nil, nodeA + "," + nodeA + "," + nodeA, 3},
	} {
		var calls atomic.Int32
		e := runtime.MustNewExecutableSchema(
			`directive @goField(batch:Boolean) on FIELD_DEFINITION
 type Query{items:[Item!]!} type Item{id:ID! node:Node @goField(batch:true)}
 interface Node{id:ID!}
 type A implements Node{id:ID! label:String! @goField(batch:true)}
 type B implements Node{id:ID! label:String! @goField(batch:true)}`,
			runtime.Resolvers(
				abstractBatchRoot{tc.nodes, tc.err, &calls},
			),
			runtime.Object[abstractBatchA]("A"),
			runtime.Object[abstractBatchB]("B"),
		)
		got := request(t, executor.New(e), "{items{node{id ...on A{label} ...on B{label}}}}")
		if tc.err == nil {
			require.Empty(t, got.Errors)
		} else {
			require.Len(t, got.Errors, 1)
			require.Equal(t, "items[0].node", got.Errors[0].Path.String())
			require.Equal(t, "bad node", got.Errors[0].Message)
		}
		require.JSONEq(t, `{"items":[`+tc.want+`]}`, string(got.Data))
		require.Equal(t, tc.calls, calls.Load())
	}
}

func (pointerRoot) Value(_ context.Context, v pointerFlag) (bool, error)   { return v.value, nil }
func (pointerRoot) Values(_ context.Context, v []pointerFlag) (int, error) { return len(v), nil }
func TestDiscoveryPointerCodecErrors(t *testing.T) {
	e := executor.New(
		runtime.MustNewExecutableSchema(
			"scalar Flag type Query{value(v:Flag!):Boolean! values(v:[Flag!]!):Int!}",
			runtime.Resolvers(pointerRoot{}),
			runtime.PointerScalar(
				"Flag",
				func(p *pointerFlag) graphql.Marshaler { return graphql.MarshalBoolean(p.value) },
				func(v any) (*pointerFlag, error) {
					if v == true {
						return nil, nil
					}
					return nil, errors.New("bad flag")
				},
			),
		),
	)
	for _, tc := range []struct{ query, path, message string }{
		{"{value(v:false)}", "value.v", "bad flag"},
		{"{values(v:[false])}", "values.v[0]", "bad flag"},
		{"{value(v:true)}", "value.v", "Flag decoder returned nil"},
	} {
		got := request(t, e, tc.query)
		require.Len(t, got.Errors, 1)
		require.Equal(t, tc.message, got.Errors[0].Message)
		require.Equal(t, tc.path, got.Errors[0].Path.String())
	}
}

func TestDiscoveryNilEmbeddedPointer(t *testing.T) {
	e := runtime.MustNewExecutableSchema(
		"type Query{item:Item!} type Item{label:String!}",
		runtime.FieldName("Item", "label", "Label"),
		runtime.Resolvers(promotedRoot{empty: true}),
	)
	got := request(t, executor.New(e), "{item{label}}")
	require.JSONEq(t, "null", string(got.Data))
	require.Len(t, got.Errors, 1)
	require.Equal(t, "item.label", got.Errors[0].Path.String())
	require.Equal(t, "internal system error", got.Errors[0].Message)
}

func (*getterItem) GetRequired() string { return "called" }
func (*getterItem) HasRequired() bool   { return false }
func TestDiscoveryNonNullGetter(t *testing.T) {
	e := runtime.MustNewExecutableSchema(
		"type Query{items:[Item!]!} type Item{required:String!}",
		runtime.Resolvers(getterRoot{}),
		runtime.Getter("Item", "required", "GetRequired", "HasRequired"),
	)
	got := request(t, executor.New(e), "{items{required}}")
	require.Empty(t, got.Errors)
	require.JSONEq(t, `{"items":[{"required":"called"},{"required":"called"}]}`, string(got.Data))
}
