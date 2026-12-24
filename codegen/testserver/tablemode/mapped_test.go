package tablemode_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/mapped/functions"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/mapped/model"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/mapped/runmode"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/tableimpl"
)

// Compare the typed codec used by ScalarFunc with the functions-mode calls.
// Keep the result alive across calls so both marshalers escape equally.
func TestIDCodecAllocations(t *testing.T) {
	ctx := t.Context()
	codec := tableimpl.NewScalar[struct{}]("ID",
		func(v model.ID) graphql.Marshaler { return graphql.MarshalString(string(v)) },
		func(v any) (model.ID, error) {
			x, err := graphql.UnmarshalString(v)
			return model.ID(x), err
		},
	)
	var out graphql.Marshaler
	var id model.ID
	var err error
	input := any("123")
	allocs := func(f func()) float64 { return testing.AllocsPerRun(1000, f) }
	directOut := allocs(func() { out = graphql.MarshalString(string(model.ID("123"))) })
	require.NotNil(t, out)
	require.InDelta(t, directOut, allocs(func() {
		out = codec.NonNull.Marshal(ctx, struct{}{}, nil, "123")
	}), 0)
	require.NotNil(t, out)
	directIn := allocs(func() {
		x, e := graphql.UnmarshalString(input)
		id, err = model.ID(x), graphql.ErrorOnPath(ctx, e)
	})
	require.NoError(t, err)
	require.Equal(t, model.ID("123"), id)
	require.InDelta(t, directIn, allocs(func() {
		id, err = codec.InValue.Unmarshal(ctx, struct{}{}, input)
	}), 0)
	require.NoError(t, err)
	require.Equal(t, model.ID("123"), id)
	t.Logf("allocs per ID: marshal %.0f, unmarshal %.0f", directOut, directIn)
}

func TestMappedEnums(t *testing.T) {
	// functions captures mapped variables when the package initializes.
	high := model.High
	t.Cleanup(func() { model.High = high })
	model.High = 99
	baseline := functions.NewExecutableSchema(functions.Config{Resolvers: functions.Root{}})
	generated := runmode.NewExecutableSchema(runmode.Config{Resolvers: runmode.Root{}})
	for _, req := range []request{
		{
			name: "omittable and mixed int",
			query: `{ count record(id:"a",token:"b",result:OK,input:{optional:"value"}) {
				... on Record { label count otherLabel }
			} }`,
			contains: []string{`"count":12`, `"count":42`, `"label":"value"`, `"otherLabel":"second"`},
		},
		{
			name: "omittable null",
			query: `{ record(id:"a",token:"b",result:OK,input:{optional:null}) {
				... on Record { label }
			} }`,
			contains: []string{`"label":"null"`},
		},
		{name: "invalid cast argument", query: `{ ids(ids:[false]) }`, contains: []string{"errors"}},
		{
			name: "casts",
			query: `{ record(id:"one",token:"secret",result:OK,input:{plain:"raw",result:ERROR,token:"x"}) {
				id ... on Record { label plain token result }
			} ids(ids:["a",null,"b"]) shop(id:"abc") }`,
			contains: []string{
				`"label":"default"`, `"plain":"raw"`, `"token":"secret"`,
				`"result":"OK"`, `"ids":["a",null,"b"]`, `"shop":"shop:abc"`,
			},
		},
		{
			name: "defaults", query: "{ access choose(input:{}) unknown }",
			contains: []string{`"access":"FULL"`, `"choose":"LOW"`, `"unknown":""`},
		},
		{
			name: "null", query: "{ access(value:null) choose(input:{level:null}) }",
			contains: []string{`"access":null`, `"choose":null`},
		},
		{
			name:     "list",
			query:    "{ levels(values:[HIGH,LOW]) access(value:LIMITED) choose(input:{level:HIGH,access:FULL}) }",
			contains: []string{`["HIGH","LOW"]`, `"choose":"HIGH"`},
		},
		{name: "unknown literal", query: "{ access(value:GUEST) }", contains: []string{"GUEST"}},
		{
			name: "unknown variable", query: "query($v:Level!){ levels(values:[$v]) }",
			variables: map[string]any{"v": "BAD"}, contains: []string{"errors"},
		},
	} {
		t.Run(req.name, func(t *testing.T) {
			want := run(t, baseline, req)
			require.Equal(t, want, run(t, generated, req))
			for _, snippet := range req.contains {
				require.Contains(t, want, snippet)
			}
		})
	}
}
