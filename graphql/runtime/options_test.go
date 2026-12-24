package runtime_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/runtime"
	"github.com/99designs/gqlgen/graphql/runtime/internal/options"
	"github.com/99designs/gqlgen/graphql/runtime/internal/options/model"
)

// Calls wait until want calls overlap, then release together.
type load struct {
	t            *testing.T
	active, peak atomic.Int32
	want         int32
	full         chan struct{}
	once         sync.Once
	limited      bool
}

func newLoad(t *testing.T, want int32) *load {
	return &load{t: t, want: want, full: make(chan struct{})}
}

func (l *load) run() {
	n := l.active.Add(1)
	defer l.active.Add(-1)
	for old := l.peak.Load(); n > old && !l.peak.CompareAndSwap(old, n); old = l.peak.Load() {
	}
	if n >= l.want {
		l.once.Do(func() {
			if l.limited {
				// Give excess workers time to overlap the first batch.
				time.Sleep(20 * time.Millisecond)
			}
			close(l.full)
		})
	}
	select {
	case <-l.full:
	case <-time.After(10 * time.Second):
		l.once.Do(func() {
			l.t.Errorf("timed out waiting for %d concurrent calls, peak %d", l.want, l.peak.Load())
			close(l.full)
		})
	}
}

type optionsRoot struct{ load *load }

func (r *optionsRoot) Account(
	_ context.Context,
	f model.AccountFilter,
	dryRun bool,
) (*model.Account, error) {
	return &model.Account{
		ID:        f.AccountID,
		CreatedAt: strconv.FormatBool(dryRun),
		Title:     f.Title,
		OwnerName: f.OwnerName,
		Kind:      1,
		Category:  f.Category,
		Labels:    append([]string{}, f.Labels...),
	}, nil
}

func (r *optionsRoot) Accounts(_ context.Context, count int) ([]*model.Account, error) {
	res := make([]*model.Account, count)
	for i := range res {
		res[i] = &model.Account{ID: strconv.Itoa(i)}
	}
	return res, nil
}

type accountLoad struct{ load *load }

func (r accountLoad) Load(context.Context, *model.Account) (int, error) {
	r.load.run()
	return 1, nil
}

// The schema has a field and a type called Account, so the generated resolver
// methods with that name live on separate values.
type optionsConfig struct{ root *optionsRoot }

func (c optionsConfig) Query() options.QueryResolver     { return c.root }
func (c optionsConfig) Account() options.AccountResolver { return accountLoad(*c.root) }

type accountArgs struct {
	Filter model.AccountFilter
	DryRun bool
}

func optionBindings(r *optionsRoot, extra ...runtime.Binding) []runtime.Binding {
	return append([]runtime.Binding{
		runtime.SkipDirective("publish"),
		runtime.StructTag("gqlgen"),
		runtime.FieldName("Account", "owner", "OwnerName"),
		runtime.FieldName("AccountFilter", "owner", "OwnerName"),
		runtime.Object[model.Account]("Account"),
		runtime.Input[model.AccountFilter]("AccountFilter"),
		runtime.Resolver(
			"Account",
			"load",
			func(ctx context.Context, a *model.Account, _ struct{}) (int, error) {
				return accountLoad(*r).Load(ctx, a)
			},
		),
		runtime.Query("account", func(ctx context.Context, a accountArgs) (*model.Account, error) {
			return r.Account(ctx, a.Filter, a.DryRun)
		}),
		runtime.Query(
			"accounts",
			func(ctx context.Context, a struct{ Count int }) ([]*model.Account, error) {
				return r.Accounts(ctx, a.Count)
			},
		),
	}, extra...)
}

// The generated baseline reads the same options from gqlgen.yml.
func TestGeneratorOptions(t *testing.T) {
	for _, q := range []string{
		`{account(filter:{account_id:"1",label:"a",owner:"o",kind:"k",tags:["x","y"]},dry_run:true){id created_at label owner kind tags}}`,
		`{account(filter:{account_id:"2",label:"b"},dry_run:false){id created_at label owner kind tags}}`,
		`{__type(name:"Account"){fields{name}} __schema{directives{name locations args{name}}}}`,
		`{accounts(count:3){id load kind}}`,
	} {
		generated := executor.New(
			options.NewExecutableSchema(
				options.Config{Resolvers: optionsConfig{&optionsRoot{newLoad(t, 1)}}},
			),
		)
		linked := executor.New(
			runtime.MustNewExecutableSchema(
				options.SDL,
				optionBindings(&optionsRoot{newLoad(t, 1)})...),
		)
		generated.Use(extension.Introspection{})
		linked.Use(extension.Introspection{})
		want := request(t, generated, q)
		require.Empty(t, want.Errors)
		require.Equal(t, want, request(t, linked, q), q)
	}
	r := &optionsRoot{newLoad(t, 1)}
	got := request(
		t,
		executor.New(runtime.MustNewExecutableSchema(options.SDL, optionBindings(r)...)),
		`{account(filter:{account_id:"1",label:"a",owner:"o",tags:["x"]},dry_run:true){id created_at label owner kind tags}}`,
	)
	require.JSONEq(
		t,
		`{"account":{"id":"1","created_at":"true","label":"a","owner":"o","kind":"basic","tags":["x"]}}`,
		string(got.Data),
	)
}

func TestWorkerLimit(t *testing.T) {
	const count = 8
	q := fmt.Sprintf("{accounts(count:%d){load}}", count)
	peak := func(want int32, build func(*optionsRoot) graphql.ExecutableSchema) int32 {
		r := &optionsRoot{newLoad(t, want)}
		r.load.limited = want < count
		require.Empty(t, request(t, executor.New(build(r)), q).Errors)
		return r.load.peak.Load()
	}
	bind := func(extra ...runtime.Binding) func(*optionsRoot) graphql.ExecutableSchema {
		return func(r *optionsRoot) graphql.ExecutableSchema {
			return runtime.MustNewExecutableSchema(options.SDL, optionBindings(r, extra...)...)
		}
	}
	require.LessOrEqual(t, peak(2, func(r *optionsRoot) graphql.ExecutableSchema {
		return options.NewExecutableSchema(options.Config{Resolvers: optionsConfig{r}})
	}), int32(2))
	require.LessOrEqual(t, peak(2, bind(runtime.WorkerLimit(2))), int32(2))
	require.EqualValues(t, count, peak(count, bind()))
	require.EqualValues(t, count, peak(count, bind(runtime.WorkerLimit(0))))
}

type limitedItem struct{ Rank int }

// Value objects and batch parents register their own list marshalers.
func TestWorkerLimitListBindings(t *testing.T) {
	const count = 8
	const sdl = "type Item {rank:Int! load:Int!} type Query {items:[Item!]!}"
	for name, bindings := range map[string][]runtime.Binding{
		"values": {
			runtime.ValueObject[limitedItem]("Item"),
			runtime.Query("items", runtime.NoArgs(func(context.Context) ([]limitedItem, error) { return make([]limitedItem, count), nil })),
		},
		"batch": {
			runtime.Object[limitedItem]("Item"),
			runtime.Batch("Item", "rank", func(_ context.Context, items []*limitedItem) ([]int, error) { return make([]int, len(items)), nil }),
			runtime.Query("items", runtime.NoArgs(func(context.Context) ([]*limitedItem, error) {
				res := make([]*limitedItem, count)
				for i := range res {
					res[i] = &limitedItem{}
				}
				return res, nil
			})),
		},
	} {
		t.Run(name, func(t *testing.T) {
			for _, limit := range []uint{0, 2} {
				want := int32(count)
				if limit > 0 {
					want = int32(limit)
				}
				l := newLoad(t, want)
				l.limited = limit > 0
				es := runtime.MustNewExecutableSchema(
					sdl,
					append(
						bindings,
						runtime.WorkerLimit(limit),
						runtime.Resolver(
							"Item",
							"load",
							func(context.Context, *limitedItem, struct{}) (int, error) { l.run(); return 1, nil },
						),
					)...)
				require.Empty(t, request(t, executor.New(es), "{items{rank load}}").Errors)
				if limit == 0 {
					require.EqualValues(t, count, l.peak.Load())
				} else {
					require.LessOrEqual(t, l.peak.Load(), int32(limit))
				}
			}
		})
	}
}

// An omittable field uses explicit setters for the whole input, including
// its renamed fields.
func TestFieldNameSetters(t *testing.T) {
	type patch struct {
		Title graphql.Omittable[*string]
		Owner string
		User  string
	}
	es := runtime.MustNewExecutableSchema(
		`input Patch {label:String owner_id:String! user:String!} type Query {show(patch:Patch!):String!}`,
		runtime.Input[patch]("Patch"),
		runtime.FieldName("Patch", "label", "Title"),
		runtime.FieldName("Patch", "owner_id", "Owner"),
		runtime.Query("show", func(_ context.Context, a struct{ Patch patch }) (string, error) {
			title, set := a.Patch.Title.ValueOK()
			return fmt.Sprintf("%t %t %s %s", set, title == nil, a.Patch.Owner, a.Patch.User), nil
		}),
	)
	e := executor.New(es)
	require.JSONEq(
		t,
		`{"show":"true true o u"}`,
		string(request(t, e, `{show(patch:{label:null,owner_id:"o",user:"u"})}`).Data),
	)
	require.JSONEq(
		t,
		`{"show":"false true o u"}`,
		string(request(t, e, `{show(patch:{owner_id:"o",user:"u"})}`).Data),
	)
}

func TestInvalidOptions(t *testing.T) {
	type item struct{ Name, Other string }
	const sdl = `directive @goField(name:String forceResolver:Boolean batch:Boolean) on FIELD_DEFINITION
directive @mark on FIELD_DEFINITION
type Item {name:String! @mark} type Query {item:Item!}`
	base := []runtime.Binding{
		runtime.Object[item]("Item"),
		runtime.Query(
			"item",
			runtime.NoArgs(
				func(context.Context) (*item, error) { return &item{Name: "n", Other: "o"}, nil },
			),
		),
	}
	name := runtime.Computed(
		"Item",
		"name",
		func(context.Context, *item) (string, error) { return "", nil },
	)
	skip := runtime.SkipDirective("mark")
	for _, tc := range []struct {
		message  string
		sdl      string
		bindings []runtime.Binding
	}{
		{"runtime: missing field directive @mark", sdl, nil},
		{"runtime: invalid directive @absent", sdl, []runtime.Binding{runtime.SkipDirective("absent")}},
		{"runtime: invalid directive @goField", sdl, []runtime.Binding{runtime.SkipDirective("goField")}},
		{"runtime: invalid directive @mark", sdl, []runtime.Binding{skip, skip}},
		{"runtime: invalid field name for Item.absent", sdl, []runtime.Binding{skip, runtime.FieldName("Item", "absent", "Name")}},
		{"runtime: missing field Absent on runtime_test.item", sdl, []runtime.Binding{skip, runtime.FieldName("Item", "name", "Absent")}},
		{"runtime: FieldName requires a stored field Item.name", sdl, []runtime.Binding{skip, name, runtime.FieldName("Item", "name", "Other")}},
		{"runtime: invalid struct tag json", sdl, []runtime.Binding{runtime.StructTag("gqlgen"), runtime.StructTag("json")}},
		{"runtime: missing resolver Item.name", strings.Replace(sdl, "@mark}", `@goField(name:"Other",forceResolver:true)}`, 1), nil},
		{"runtime: Item.name requires Batch, BatchArg or BatchQueryReference", strings.Replace(sdl, "@mark}", "@goField(batch:true)}", 1), nil},
		{"runtime: Item.name requires Batch, BatchArg or BatchQueryReference", strings.Replace(sdl, "@mark}", "@goField(batch:true forceResolver:false)}", 1), []runtime.Binding{name}},
		{"runtime: batch resolver is not supported for Query.item", strings.Replace(sdl, "item:Item!", "item:Item! @goField(batch:true)", 1), []runtime.Binding{skip}},
	} {
		t.Run(tc.message, func(t *testing.T) {
			require.PanicsWithValue(t, tc.message, func() {
				runtime.MustNewExecutableSchema(tc.sdl, append(tc.bindings, base...)...)
			})
		})
	}
	// A registered name takes precedence over the annotation in the SDL.
	es := runtime.MustNewExecutableSchema(
		strings.Replace(sdl, "@mark}", `@goField(name:"Absent")}`, 1),
		append(base, runtime.FieldName("Item", "name", "Other"))...)
	require.JSONEq(
		t,
		`{"item":{"name":"o"}}`,
		string(request(t, executor.New(es), "{item{name}}").Data),
	)
}
