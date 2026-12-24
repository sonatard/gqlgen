package tablemode_test

import (
	"context"
	_ "embed"
	"slices"
	"time"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/functions"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/internal/guard"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/models"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/resolvers"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

//go:embed schema.graphql
var mainSDL string

// Apply the execution changes of the guard plugin while retaining the source
// schema for operation validation and introspection.
func guardedSchema(sdl string) *ast.Schema {
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: sdl})
	if err := (guard.Plugin{}).MutateSchema(schema); err != nil {
		panic(err)
	}
	// These generator options are implemented by the typed bindings below.
	for _, def := range schema.Types {
		def.Directives = slices.DeleteFunc(
			def.Directives,
			func(d *ast.Directive) bool { return d.Name == "goModel" },
		)
	}
	return schema
}

func mainRuntime() graphql.ExecutableSchema {
	var complexity struct {
		Human struct {
			Height func(int, models.LengthUnit) int
		}
		Droid  struct{ Friends func(int) int }
		Priced struct {
			LowCost, Plain   func(int) int
			HighCost, Scaled func(int, int) int
		}
	}
	complexity.Human.Height = resolvers.HeightComplexity
	complexity.Droid.Friends = resolvers.FriendsComplexity
	complexity.Priced.LowCost = resolvers.CostComplexity(100)
	complexity.Priced.HighCost = resolvers.CostTimesComplexity(1000)
	complexity.Priced.Plain = resolvers.CostComplexity(10000)
	complexity.Priced.Scaled = resolvers.CostTimesComplexity(100000)
	m, h, d, ship := resolvers.Mutation{}, resolvers.Human{}, resolvers.Droid{}, resolvers.Starship{}
	q, s := resolvers.Query{}, resolvers.Subscription{}
	return runtime.MustLinkSchema(
		guardedSchema(mainSDL),
		runtime.ValidationSchema(
			gqlparser.MustLoadSchema(&ast.Source{Input: mainSDL}),
		),
		runtime.Complexity(&complexity),
		runtime.Interface[models.Node](
			"Node",
		),
		runtime.Interface[models.Character]("Character"),
		runtime.Union[models.SearchResult]("SearchResult"),
		runtime.Enum[models.Mood]("Mood"),
		runtime.Enum[models.LengthUnit]("LengthUnit"),
		runtime.Scalar[models.Code]("Code"),
		runtime.Scalar[models.Tag]("Tag"),
		runtime.ScalarFunc("Map", graphql.MarshalMap, graphql.UnmarshalMap),
		runtime.ScalarFunc("Time", graphql.MarshalTime, graphql.UnmarshalTime),
		runtime.ScalarFunc("Bytes", models.MarshalBytes, models.UnmarshalBytes),
		runtime.ScalarFunc("Fragile", models.MarshalFragile, models.UnmarshalFragile),
		runtime.ScalarFunc("Label", graphql.MarshalString, graphql.UnmarshalString),
		runtime.ScalarFunc("Noted", graphql.MarshalString, graphql.UnmarshalString),
		runtime.Matrix("Int", graphql.MarshalInt),
		runtime.MapObject[models.Bag]("Bag"),
		runtime.Input[map[string]any]("MapInput"),
		runtime.ExecutableDirective("logQuery", simpleDirective(resolvers.LogQuery)),
		runtime.ExecutableDirective("logMutation", simpleDirective(resolvers.LogMutation)),
		runtime.ExecutableDirective("logSubscription", simpleDirective(resolvers.LogSubscription)),
		runtime.ExecutableDirective(
			"trace",
			func(ctx context.Context, obj any, next graphql.Resolver, a struct{ Label *string }) (any, error) {
				return resolvers.Trace(ctx, obj, next, a.Label)
			},
		),
		runtime.Directive("explode", simpleDirective(resolvers.Explode)),
		runtime.Directive("retype", simpleDirective(resolvers.Retype)),
		runtime.Directive("validReview", simpleDirective(resolvers.ValidReview)),
		runtime.MissingDirective("missing"),
		runtime.Directive(
			"length",
			func(ctx context.Context, obj any, next graphql.Resolver, a struct {
				Min int
				Max *int
			},
			) (any, error) {
				return resolvers.Length(ctx, obj, next, a.Min, a.Max)
			},
		),
		runtime.Directive(
			"order",
			func(ctx context.Context, obj any, next graphql.Resolver, a struct{ Name string }) (any, error) {
				return resolvers.Order(ctx, obj, next, a.Name)
			},
		),
		runtime.Directive(
			"note",
			func(ctx context.Context, obj any, next graphql.Resolver, a struct{ Text *string }) (any, error) {
				return resolvers.Note(ctx, obj, next, a.Text)
			},
		),
		runtime.Directive(
			"nulled",
			func(ctx context.Context, obj any, next graphql.Resolver, a struct {
				Names []string
				Data  map[string]any
			},
			) (any, error) {
				return resolvers.Nulled(ctx, obj, next, a.Names, a.Data)
			},
		),
		runtime.Directive(
			"probe",
			func(ctx context.Context, obj any, next graphql.Resolver, a struct {
				RawArgs, AsMap, It, Nil *string
				True, On                *bool
			},
			) (any, error) {
				return resolvers.Probe(
					ctx,
					obj,
					next,
					a.RawArgs,
					a.AsMap,
					a.It,
					a.Nil,
					a.True,
					a.On,
				)
			},
		),
		runtime.Resolver("Human", "friends", noFieldArgs(h.Friends)),
		runtime.Resolver("Human", "starships", noFieldArgs(h.Starships)),
		runtime.Resolver("Droid", "friends", noFieldArgs(d.Friends)),
		runtime.ModelMethod(
			"Droid",
			"primaryFunction",
			true,
			func(ctx context.Context, p *models.Droid, _ struct{}) (string, error) { return p.PrimaryFunction(ctx) },
		),
		runtime.ModelMethod(
			"Human",
			"height",
			false,
			func(_ context.Context, p *models.Human, a struct{ Unit models.LengthUnit }) (float64, error) {
				return p.Height(a.Unit), nil
			},
		),
		runtime.ModelMethod(
			"Starship",
			"length",
			false,
			func(_ context.Context, p *models.Starship, a struct{ Unit models.LengthUnit }) (float64, error) {
				return p.Length(a.Unit)
			},
		),
		runtime.ModelMethod(
			"Human",
			"greet",
			false,
			func(_ context.Context, p *models.Human, a struct{ B, A models.Money }) (string, error) {
				return p.Greet(a.B, a.A), nil
			},
		),
		runtime.ModelMethod(
			"Human",
			"greetOrder",
			false,
			func(_ context.Context, p *models.Human, a struct{ B, A string }) (string, error) {
				return p.GreetOrder(a.B, a.A), nil
			},
		),
		runtime.OptionalString("Human", "nickname", (*models.Human).Nickname),
		runtime.Object[models.Human]("Human"),
		runtime.StoredField("Human", "massIn"),
		runtime.Batch("Droid", "lastSeen", d.LastSeen),
		runtime.Batch("Starship", "crew", ship.Crew),
		runtime.Batch("Starship", "miscount", ship.Miscount),
		runtime.BatchArg("Starship", "rating", ship.Rating),
		runtime.QueryReference[models.Query]("Summary", "query"),
		runtime.BatchQueryReference[*models.Query]("Starship", "query"),
		runtime.Object[models.Droid]("Droid"),
		runtime.Object[models.Starship]("Starship"),
		runtime.Object[models.Review]("Review"),
		runtime.Object[models.NullChain]("NullChain"),
		runtime.Object[models.Summary]("Summary"),
		runtime.Object[models.BagHolder]("BagHolder"),
		runtime.Input[models.ReviewInput]("ReviewInput"),
		runtime.Input[models.TagInput]("TagInput"),
		runtime.Input[models.MissingInput]("MissingInput"),
		runtime.Input[models.ProbeInput]("ProbeInput"),
		runtime.Input[models.NoteInput]("NoteInput"),
		runtime.Input[models.RetypeInput]("RetypeInput"),
		runtime.Input[models.ShapesInput]("ShapesInput"),
		runtime.Query(
			"hero",
			func(ctx context.Context, a struct{ Episode *models.Episode }) (models.Character, error) {
				return q.Hero(ctx, a.Episode)
			},
		),
		runtime.Query(
			"human",
			func(ctx context.Context, a struct{ ID string }) (*models.Human, error) { return q.Human(ctx, a.ID) },
		),
		runtime.Query(
			"droid",
			func(ctx context.Context, a struct{ ID string }) (*models.Droid, error) { return q.Droid(ctx, a.ID) },
		),
		runtime.Query(
			"node",
			func(ctx context.Context, a struct{ ID string }) (models.Node, error) { return q.Node(ctx, a.ID) },
		),
		runtime.Query(
			"search",
			func(ctx context.Context, a struct{ Text string }) ([]models.SearchResult, error) {
				return q.Search(ctx, a.Text)
			},
		),
		runtime.Query(
			"starship",
			func(ctx context.Context, a struct{ ID string }) (*models.Starship, error) {
				return q.Starship(ctx, a.ID)
			},
		),
		runtime.Query("reviews", func(ctx context.Context, a struct {
			Episode models.Episode
			Since   *time.Time
		},
		) ([]*models.Review, error) {
			return q.Reviews(ctx, a.Episode, a.Since)
		}),
		runtime.Query(
			"echoReview",
			func(ctx context.Context, a struct{ Input models.ReviewInput }) (*models.Review, error) {
				return q.EchoReview(ctx, a.Input)
			},
		),
		runtime.Query(
			"echoReviews",
			func(ctx context.Context, a struct{ Inputs []*models.ReviewInput }) ([]*models.Review, error) {
				return q.EchoReviews(ctx, a.Inputs)
			},
		),
		runtime.Query(
			"echoMap",
			func(ctx context.Context, a struct{ Input map[string]any }) (map[string]any, error) {
				return q.EchoMap(ctx, a.Input)
			},
		),
		runtime.Query("nullChain", runtime.NoArgs(q.NullChain)),
		runtime.Query("failing", runtime.NoArgs(q.Failing)),
		runtime.Query("failingOptional", runtime.NoArgs(q.FailingOptional)),
		runtime.Query("panicking", runtime.NoArgs(q.Panicking)),
		runtime.Query("summary", runtime.NoArgs(q.Summary)),
		runtime.Query("secretNumber", runtime.NoArgs(q.SecretNumber)),
		runtime.Query("tag", func(ctx context.Context, a struct {
			Input models.TagInput
			Eps   *float64
		},
		) (string, error) {
			return q.Tag(ctx, a.Input, a.Eps)
		}),
		runtime.Query(
			"fragile",
			func(ctx context.Context, a struct{ Value string }) (*models.Fragile, error) {
				return q.Fragile(ctx, a.Value)
			},
		),
		runtime.Query(
			"fragileRequired",
			func(ctx context.Context, a struct{ Value string }) (models.Fragile, error) {
				return q.FragileRequired(ctx, a.Value)
			},
		),
		runtime.Query(
			"fragiles",
			func(ctx context.Context, a struct{ Values []string }) ([]models.Fragile, error) {
				return q.Fragiles(ctx, a.Values)
			},
		),
		runtime.Query(
			"special",
			func(ctx context.Context, a struct{ Kind string }) (*float64, error) { return q.Special(ctx, a.Kind) },
		),
		runtime.Query(
			"specialRequired",
			func(ctx context.Context, a struct{ Kind string }) (float64, error) {
				return q.SpecialRequired(ctx, a.Kind)
			},
		),
		runtime.Query("exploding", runtime.NoArgs(q.Exploding)),
		runtime.Query(
			"decodeInputs",
			func(ctx context.Context, a struct{ Raw map[string]any }) (string, error) {
				return q.DecodeInputs(ctx, a.Raw)
			},
		),
		runtime.Query("nulledNonNull", runtime.NoArgs(q.NulledNonNull)),
		runtime.Query("bagHolder", runtime.NoArgs(q.BagHolder)),
		runtime.Query("probed", func(ctx context.Context, a struct {
			X     *string
			Input *models.ProbeInput
		},
		) (*string, error) {
			return q.Probed(ctx, a.X, a.Input)
		}),
		runtime.Query("missingField", runtime.NoArgs(q.MissingField)),
		runtime.Query(
			"missingArg",
			func(ctx context.Context, a struct{ X *string }) (*string, error) { return q.MissingArg(ctx, a.X) },
		),
		runtime.Query(
			"missingInput",
			func(ctx context.Context, a struct{ Input *models.MissingInput }) (*string, error) {
				return q.MissingInput(ctx, a.Input)
			},
		),
		runtime.Query("pluginGuarded", runtime.NoArgs(q.PluginGuarded)),
		runtime.Query(
			"pluginTrimmed",
			func(ctx context.Context, a struct{ Text string }) (string, error) {
				return q.PluginTrimmed(ctx, a.Text)
			},
		),
		runtime.Query("pluginRequired", runtime.NoArgs(q.PluginRequired)),
		runtime.Query("noted", func(ctx context.Context, a struct {
			X     *string
			Input *models.NoteInput
		},
		) (*string, error) {
			return q.Noted(ctx, a.X, a.Input)
		}),
		runtime.Query(
			"retyped",
			func(ctx context.Context, a struct{ Blob []byte }) (*string, error) { return q.Retyped(ctx, a.Blob) },
		),
		runtime.Query(
			"retypedInput",
			func(ctx context.Context, a struct{ Input models.RetypeInput }) (*string, error) {
				return q.RetypedInput(ctx, a.Input)
			},
		),
		runtime.Query("retypedField", runtime.NoArgs(q.RetypedField)),
		runtime.Query(
			"shapes",
			func(ctx context.Context, a struct{ Input models.ShapesInput }) (*string, error) {
				return q.Shapes(ctx, a.Input)
			},
		),
		runtime.Query("priced", runtime.NoArgs(q.Priced)),
		runtime.Object[models.Priced]("Priced"),
		runtime.ModelMethod(
			"Priced", "low_cost", false,
			func(_ context.Context, p *models.Priced, _ struct{}) (int, error) {
				return p.LowCost(), nil
			},
		),
		runtime.ModelMethod(
			"Priced", "high_cost", false,
			func(_ context.Context, p *models.Priced, a struct{ Times int }) (int, error) {
				return p.HighCost(a.Times), nil
			},
		),
		runtime.ModelMethod(
			"Priced", "plain", false,
			func(_ context.Context, p *models.Priced, _ struct{}) (int, error) {
				return p.Plain(), nil
			},
		),
		runtime.ModelMethod(
			"Priced", "scaled", false,
			func(_ context.Context, p *models.Priced, a struct{ By int }) (int, error) {
				return p.Scaled(a.By), nil
			},
		),
		runtime.Query("fleet", runtime.NoArgs(q.Fleet)),
		runtime.Query("fleets", runtime.NoArgs(q.Fleets)),
		runtime.Subscription(
			"tickBatches",
			func(ctx context.Context, a struct{ Count int }) (<-chan []*models.Tick, error) {
				return s.TickBatches(ctx, a.Count)
			},
		),
		runtime.Mutation("createReview", func(ctx context.Context, a struct {
			Episode models.Episode
			Review  models.ReviewInput
		},
		) (*models.Review, error) {
			return m.CreateReview(ctx, a.Episode, a.Review)
		}),
		runtime.Mutation(
			"setRole",
			func(ctx context.Context, a struct{ Role models.Role }) (models.Role, error) {
				return m.SetRole(ctx, a.Role)
			},
		),
		runtime.Enum[models.Role]("Role"),
		runtime.Enum[models.Episode]("Episode"),
		runtime.Scalar[models.Money]("Money"),
		runtime.Input[models.NestedInput]("NestedInput"),
		runtime.Directive("nullify", simpleDirective(resolvers.Nullify)),
		runtime.Directive("trimArg", simpleDirective(resolvers.TrimArg)),
		runtime.Directive("upper", simpleDirective(resolvers.Upper)),
		runtime.Input[models.ResolvedInput]("ResolvedInput"),
		runtime.InputField("ResolvedInput", "shout", resolvers.ResolvedInput{}.Shout),
		runtime.Query(
			"echoResolved",
			func(ctx context.Context, a struct{ Input models.ResolvedInput }) (string, error) {
				return q.EchoResolved(ctx, a.Input)
			},
		),
		runtime.Input[models.OmittableInput]("OmittableInput"),
		runtime.Query(
			"echoOmittable",
			func(ctx context.Context, a struct{ Input models.OmittableInput }) (string, error) {
				return q.EchoOmittable(ctx, a.Input)
			},
		),
		runtime.Query(
			"echoNullified",
			func(ctx context.Context, a struct{ Value *string }) (string, error) {
				return q.EchoNullified(ctx, a.Value)
			},
		),
		runtime.Query(
			"money",
			func(ctx context.Context, a struct{ Amount models.Money }) (models.Money, error) {
				return q.Money(ctx, a.Amount)
			},
		),
		runtime.Query("roles", runtime.NoArgs(q.Roles)),
		runtime.Query("withDefaults", func(ctx context.Context, a struct {
			A *int
			B *string
			C []models.Episode
			D *models.NestedInput
		},
		) (string, error) {
			return q.WithDefaults(ctx, a.A, a.B, a.C, a.D)
		}),
		runtime.Query(
			"trimmed",
			func(ctx context.Context, a struct{ Text string }) (string, error) { return q.Trimmed(ctx, a.Text) },
		),
		runtime.Query("stubbed", runtime.NoArgs(q.Stubbed)),
		runtime.Directive(
			"auth",
			func(ctx context.Context, obj any, next graphql.Resolver, a struct{ Role models.Role }) (any, error) {
				return resolvers.Auth(ctx, obj, next, a.Role)
			},
		),
		runtime.Directive("argNote", simpleDirective(resolvers.ArgNote)),
		runtime.Directive(
			"tagged",
			func(ctx context.Context, obj any, next graphql.Resolver, a struct {
				Note  *string
				Ratio *float64
			},
			) (any, error) {
				return resolvers.Tagged(ctx, obj, next, a.Note, a.Ratio)
			},
		),
		runtime.Query("nulledRatio", runtime.NoArgs(q.NulledRatio)),
		runtime.Subscription("secretTicks", runtime.NoArgs(s.SecretTicks)),
		runtime.Object[models.Tick]("Tick"),
		runtime.ComputedMethod("Tick", "fail", (*models.Tick).Fail),
		runtime.Subscription("ticks", func(ctx context.Context, a struct {
			Count          int
			FailAt, NullAt *int
		},
		) (<-chan *models.Tick, error) {
			return s.Ticks(ctx, a.Count, a.FailAt, a.NullAt)
		}),
		runtime.Subscription("requiredTicks", func(ctx context.Context, a struct {
			Count  int
			NullAt *int
		},
		) (<-chan *models.Tick, error) {
			return s.RequiredTicks(ctx, a.Count, a.NullAt)
		}),
		runtime.Subscription("failingStream", runtime.NoArgs(s.FailingStream)),
		runtime.Subscription("panickingStream", runtime.NoArgs(s.PanickingStream)),
	)
}

func simpleDirective(
	fn func(context.Context, any, graphql.Resolver) (any, error),
) func(context.Context, any, graphql.Resolver, struct{}) (any, error) {
	return func(ctx context.Context, obj any, next graphql.Resolver, _ struct{}) (any, error) {
		return fn(ctx, obj, next)
	}
}

//go:embed defaults/schema.graphql
var defaultsSDL string

func defaultsRuntime() graphql.ExecutableSchema {
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: defaultsSDL})
	def := schema.Types["MapDefaultsInput"]
	def.Directives = slices.DeleteFunc(
		def.Directives,
		func(d *ast.Directive) bool { return d.Name == "goModel" },
	)
	return runtime.MustLinkSchema(
		schema,
		runtime.ScalarFunc("Map", graphql.MarshalMap, graphql.UnmarshalMap),
		runtime.Input[models.DefaultsInput]("DefaultsInput"),
		runtime.Input[map[string]any]("MapDefaultsInput"),
		runtime.Directive(
			"keep",
			func(ctx context.Context, obj any, next graphql.Resolver, a struct{ Data map[string]any }) (any, error) {
				return resolvers.Keep(ctx, obj, next, a.Data)
			},
		),
		runtime.Directive(
			"pass",
			func(ctx context.Context, obj any, next graphql.Resolver, _ struct{}) (any, error) {
				return resolvers.Pass(ctx, obj, next)
			},
		),
		runtime.Query("echo", func(ctx context.Context, a struct {
			Input models.DefaultsInput
			AsMap map[string]any
		},
		) (string, error) {
			return resolvers.EchoDefaults(ctx, a.Input, a.AsMap)
		}),
	)
}

func autoMain() graphql.ExecutableSchema {
	var complexity struct {
		Human struct {
			Height func(int, models.LengthUnit) int
		}
		Droid  struct{ Friends func(int) int }
		Priced struct {
			LowCost, Plain   func(int) int
			HighCost, Scaled func(int, int) int
		}
	}
	complexity.Human.Height = resolvers.HeightComplexity
	complexity.Droid.Friends = resolvers.FriendsComplexity
	complexity.Priced.LowCost = resolvers.CostComplexity(100)
	complexity.Priced.HighCost = resolvers.CostTimesComplexity(1000)
	complexity.Priced.Plain = resolvers.CostComplexity(10000)
	complexity.Priced.Scaled = resolvers.CostTimesComplexity(100000)
	s, d, ship := resolvers.Subscription{}, resolvers.Droid{}, resolvers.Starship{}
	return runtime.MustLinkSchema(
		guardedSchema(
			mainSDL,
		),
		runtime.Resolvers(functions.Resolver{}),
		runtime.Directives(functions.SharedDirectives()),
		runtime.ValidationSchema(
			gqlparser.MustLoadSchema(&ast.Source{Input: mainSDL}),
		),
		runtime.Complexity(&complexity),
		runtime.Interface[models.Node](
			"Node",
		),
		runtime.Interface[models.Character]("Character"),
		runtime.Union[models.SearchResult]("SearchResult"),
		runtime.Enum[models.Mood]("Mood"),
		runtime.Enum[models.LengthUnit]("LengthUnit"),
		runtime.Scalar[models.Code]("Code"),
		runtime.Scalar[models.Tag]("Tag"),
		runtime.ScalarFunc("Map", graphql.MarshalMap, graphql.UnmarshalMap),
		runtime.ScalarFunc("Time", graphql.MarshalTime, graphql.UnmarshalTime),
		runtime.ScalarFunc("Bytes", models.MarshalBytes, models.UnmarshalBytes),
		runtime.ScalarFunc("Fragile", models.MarshalFragile, models.UnmarshalFragile),
		runtime.ScalarFunc("Label", graphql.MarshalString, graphql.UnmarshalString),
		runtime.ScalarFunc("Noted", graphql.MarshalString, graphql.UnmarshalString),
		runtime.Matrix("Int", graphql.MarshalInt),
		runtime.MapObject[models.Bag]("Bag"),
		runtime.Input[map[string]any]("MapInput"),
		runtime.ModelMethod(
			"Human",
			"greet",
			false,
			func(_ context.Context, p *models.Human, a struct{ B, A models.Money }) (string, error) {
				return p.Greet(a.B, a.A), nil
			},
		),
		runtime.ModelMethod(
			"Human",
			"greetOrder",
			false,
			func(_ context.Context, p *models.Human, a struct{ B, A string }) (string, error) {
				return p.GreetOrder(a.B, a.A), nil
			},
		),
		runtime.OptionalString("Human", "nickname", (*models.Human).Nickname),
		runtime.Object[models.Human]("Human"),
		runtime.StoredField("Human", "massIn"),
		runtime.Batch("Droid", "lastSeen", d.LastSeen),
		runtime.Batch("Starship", "crew", ship.Crew),
		runtime.Batch("Starship", "miscount", ship.Miscount),
		runtime.BatchArg("Starship", "rating", ship.Rating),
		runtime.QueryReference[models.Query]("Summary", "query"),
		runtime.BatchQueryReference[*models.Query]("Starship", "query"),
		runtime.Object[models.Droid]("Droid"),
		runtime.Object[models.Starship]("Starship"),
		runtime.Object[models.Review]("Review"),
		runtime.Object[models.NullChain]("NullChain"),
		runtime.Object[models.Summary]("Summary"),
		runtime.Object[models.BagHolder]("BagHolder"),
		runtime.Input[models.ReviewInput]("ReviewInput"),
		runtime.Input[models.TagInput]("TagInput"),
		runtime.Input[models.MissingInput]("MissingInput"),
		runtime.Input[models.ProbeInput]("ProbeInput"),
		runtime.Input[models.NoteInput]("NoteInput"),
		runtime.Input[models.RetypeInput]("RetypeInput"),
		runtime.Input[models.ShapesInput]("ShapesInput"),
		runtime.Subscription(
			"tickBatches",
			func(ctx context.Context, a struct{ Count int }) (<-chan []*models.Tick, error) {
				return s.TickBatches(ctx, a.Count)
			},
		),
		runtime.Enum[models.Role]("Role"),
		runtime.Enum[models.Episode]("Episode"),
		runtime.Scalar[models.Money]("Money"),
		runtime.Input[models.NestedInput]("NestedInput"),
		runtime.Input[models.ResolvedInput]("ResolvedInput"),
		runtime.InputField("ResolvedInput", "shout", resolvers.ResolvedInput{}.Shout),
		runtime.Input[models.OmittableInput]("OmittableInput"),
		runtime.Subscription("secretTicks", runtime.NoArgs(s.SecretTicks)),
		runtime.Object[models.Tick]("Tick"),
		runtime.ComputedMethod("Tick", "fail", (*models.Tick).Fail),
		runtime.Subscription("ticks", func(ctx context.Context, a struct {
			Count          int
			FailAt, NullAt *int
		},
		) (<-chan *models.Tick, error) {
			return s.Ticks(ctx, a.Count, a.FailAt, a.NullAt)
		}),
		runtime.Subscription("requiredTicks", func(ctx context.Context, a struct {
			Count  int
			NullAt *int
		},
		) (<-chan *models.Tick, error) {
			return s.RequiredTicks(ctx, a.Count, a.NullAt)
		}),
		runtime.Subscription("failingStream", runtime.NoArgs(s.FailingStream)),
		runtime.Subscription("panickingStream", runtime.NoArgs(s.PanickingStream)),
	)
}
