# Zero-codegen experiment

## Generate a runtime adapter (experimental)

Keep your resolver implementations and server setup. Set the mode in
`gqlgen.yml` and rerun gqlgen without extra build tags.

```yaml
exec:
  mode: runtime
  filename: graph/generated.go
  package: graph
```

Both layouts generate the usual interfaces, configuration, embedded SDL
and `NewExecutableSchema`. The constructor links resolvers and directives
at startup. Models and resolver stubs use the usual generators. Incremental
generation rebuilds the adapter in full.

With `exec.mode: runtime`, gqlgen emits uncalled Go functions that reference
model fields and methods the runtime looks up by name. Static analyzers can
see these uses, and removing or renaming a referenced member causes a compile
error in the existing adapter.

The generator emits one mapping per enum configured with `@goEnum` or
`enum_values`. As in functions mode, this mapping takes precedence over
MarshalGQL and UnmarshalGQL. An unmapped output value encodes as an empty string.

For named scalar and enum types without methods, generated Go code uses the
conversion and codec selected by gqlgen. A scalar can have additional Go
types for individual fields and arguments. Lists and Omittable must share
one primary element type per scalar. A custom scalar can use paired functions accepting
and returning the same pointer type. Built-in scalar inputs can use
UnmarshalGQLContext on the model. Custom context functions and context
output methods are unsupported.

Generation checks field, argument and input model types against the selected
bindings. It cannot prove reflection-based method and field lookup, custom
codec behavior, or changes made by plugins after these checks. Object fields can return a nested
mutation or subscription root. A nested subscription reads one event.
Lists of these roots and direct references from another root are unsupported.

The adapter binds subscription context events, getter methods with
optional presence checks, and promoted output fields. With a `federation`
section, gqlgen generates the same service and entity methods as functions
mode and links them in `NewExecutableSchema`. The federation file contains
the execution context and input adapters for keys, representations and
preloaded fields. Computed requires adds an internal argument to the
execution schema only. No manual entity bindings are needed. Plugins that call generated execution helpers
need functions mode. The discovery restrictions below still apply. Validate
the adapter by constructing the schema in a test, since reflection checks
resolver signatures at startup.

## Register bindings manually

Build execution tables from SDL, Go models and typed resolver registrations at
startup. The application needs no generated files. Use MustNewExecutableSchema
for query, mutation and subscription fields. Match exported argument fields by
name, ignoring case. For a resolver taking only context, use
`runtime.Query("me", runtime.NoArgs(r.Me))`. NoArgs also works with
mutations and subscriptions. A resolver may take an empty struct instead.

```go
type Filters struct {
    Prefix *string
    Limit int
}
type Patch struct {
    Name graphql.Omittable[*string]
}
type Update struct {
    ID string
    Patch Patch
}

es := runtime.MustNewExecutableSchema(sdl,
    runtime.Object[User]("User"),
    runtime.Input[Patch]("Patch"),
    runtime.Query("users", r.Users), // func(context.Context, Filters) ([]*User, error)
    runtime.Mutation("updateUser", r.UpdateUser), // func(context.Context, Update) (*User, error)
)
```

Register every root field in the SDL. Mutation-only schemas can omit Query. A nullable scalar argument maps to a
pointer unless its Go type is a map or slice, which can already be nil. For a nullable scalar inside an input object, use Omittable to
distinguish an absent field from an explicit null. See the
[operation tests](operations_test.go) for a complete example.

Explicit resolvers and directives share pooled argument structs and typed setters
for common scalars. Other types use reflect.Value.Set. Each call passes
the struct by value and clears the temporary storage before reuse.
These typed adapters avoid reflect.Value.Call.

## Reuse a generated resolver root

Pass an existing ResolverRoot implementation and the directive function struct.
Keep the generated Go interfaces or provide equivalent declarations.

```go
es := runtime.MustNewExecutableSchema(sdl,
    runtime.Resolvers(root),
    runtime.Directives(dirs),
    runtime.Object[Photo]("Photo"), // concrete member returned through Media
    runtime.ScalarFunc("Time", graphql.MarshalTime, graphql.UnmarshalTime),
    runtime.SkipDirective("metadata"),
)
```

Each factory runs once during linking. Return a resolver safe to share across
requests. Query and mutation methods receive context followed by arguments
in SDL order. Object resolvers also receive the parent after context. Use
`@goField(batch: true)` for a slice of parents and a slice of results.
A model method may omit context and the trailing error. Reflection cannot
read Go parameter names. Use ModelMethod for a different argument order,
especially when arguments have identical types. The generated adapter
supplies MethodOrder for reordered parameters and Stream for subscription
channels. Manual registrations can use Subscription.

Discovery follows signatures and stored fields. Register concrete types
hidden behind interfaces or unions with Object. Supply codecs for custom
scalars without marshaling methods. Explicit bindings take precedence.
The linker still checks the resulting signatures. For manual bindings,
use one Go type per scalar unless you register alternate codecs.
Linking reports discovery failures together. Later table validation may
still stop at the first invalid binding. gqlgencheck checks field type
annotations it can reach from a static Resolvers call. It cannot validate
the full dynamically discovered schema.

Discovery uses reflect.Method, which can retain unrelated exported methods
in the executable. Most requests use reflect.Value.Call and allocate argument
and result slices. Context-only string and boolean root calls and directives
without arguments have direct adapters. Measure link time, binary size and
request allocations before switching a large service. Keep typed bindings
for frequently called fields.

The [context propagation example](../../_examples/contextpropagation/runtime.go)
reuses a field directive and a child resolver with the generated baseline.
See [the option table](#options-from-gqlgenyml) for generator settings.

Root arguments, results and input fields can use nested lists. Each GraphQL
list adds one Go slice dimension. For example, `[[Int]]` maps to `[][]*int`
and `[[Filter!]!]!` maps to `[][]*Filter` for an input object Filter.
The linker reuses the inner list codec and honors explicit row registrations.
Two-dimensional built-in scalar lists use the same typed list functions as
generated Table code. Deeper levels use reflection on the outer slices.
Use []string for [String!] and []*string for [String]. A nullable list maps
to a nil slice when omitted or null. An empty list maps to a non-nil empty
slice. Input object lists use []*T for both nullable and non-null elements.
Register each input type once with Input. Registration order does not matter.
See [the list and directive tests](lists_test.go).

## Organize large schemas

Use Objects and Inputs for large sets of models. Each exported field
declares a GraphQL name and a pointer to its Go model. The descriptor
is only a type. The linker never allocates a descriptor instance.

```go
type ObjectsWithItems struct {
    Category *model.Category
    Collection *model.Collection
}
type Filters struct {
    CategoryFilter *model.CategoryFilter
    ItemFilter *model.ItemFilter
}

func models() []runtime.Binding {
    return []runtime.Binding{
        runtime.Objects[ObjectsWithItems]("items"),
        runtime.Inputs[Filters](),
    }
}
```

Here both objects expose a stored field named items that accepts arguments.
Omit the argument for ordinary objects. Group models with the same stored
fields together or keep individual Object, Input and StoredField bindings.
Both checkers expand groups into individual registrations when the names
are constant. This reduces the number of calls the Go compiler handles
without changing the execution tables or requiring generated files.

For thousands of bindings, a single variadic constructor call can generate
large Go stack maps. Measure the stripped binary and compiler memory with
your Go version. If these costs are significant, split registrations into
functions by domain and combine the slices at startup.

```go
func userBindings(r *Resolvers) []runtime.Binding {
    return []runtime.Binding{
        runtime.Object[User]("User"),
        runtime.Input[Patch]("Patch"),
        runtime.Query("users", r.Users),
        runtime.Mutation("updateUser", r.UpdateUser),
    }
}

func newSchema(sdl string, r *Resolvers) graphql.ExecutableSchema {
    bindings := slices.Concat(userBindings(r), productBindings(r))
    return runtime.MustNewExecutableSchema(sdl, bindings...)
}
```

Both checkers follow non-generic functions whose only statement
returns a fresh `[]runtime.Binding{...}` literal. Helpers may take resolver
arguments. Keep registration names constant inside each helper. Pass the
slice directly, combine groups with `slices.Concat(first(), second(), third())`
from the standard library or `append(first(), second()...)`, or
declare a local slice and use consecutive `bindings = append(bindings,
group()...)` assignments immediately before returning the schema. Keep that
sequence at the top level of the constructor and avoid other uses of the slice.

For a helper in another package, export the function and call it directly,
for example `append(catalog.Models(), catalog.Queries()...)`. Both checkers
report errors at the imported helper call. Each helper must contain only
supported registrations. The vet driver passes type information between
packages, and the standalone command loads the helper package on demand.

Conditional groups, shared mutable slices and `slices.Concat(groups...)`
are dynamic. The standalone checker rejects them. For an unresolved slice,
vet skips registration checks and startup validation still applies.

## Check registrations with go vet

Build the experimental analyzer once and run it in the application module.

```sh
go build -o /tmp/gqlgencheck github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck
go vet -vettool=/tmp/gqlgencheck ./...
```

Pass constant SDL or a package-local string declared with a single literal
`//go:embed` file path directly to MustNewExecutableSchema. The checker
validates root names, argument structs, results, and exported fields of
Object and Input registrations. It checks pointers, list elements and
nullable scalar inputs wrapped in graphql.Omittable.

- Interface and Union require registered models that implement the Go
  interface. Each member must have a distinct concrete Go type.
- Field, Computed and Batch check the parent and result types. Batch uses
  the result per parent. Field and Method also check their scalar argument.
- Resolver and ModelMethod check the argument struct against the field.
  BatchArg checks one shared argument and the result per parent.
  OptionalString requires a nullable String field without arguments.
- Directive checks registration, supported SDL locations and argument
  types. ExecutableDirective accepts FIELD, QUERY, MUTATION and SUBSCRIPTION.
  MissingDirective explicitly marks a declared directive as unconfigured.
  SkipDirective accepts one that has no runtime behavior.
- FieldName and StructTag change the Go fields that Object and Input checks
  compare. A FieldName for a field with a resolver is an error.
- QueryReference and BatchQueryReference count as explicit field bindings.
  ValueObject uses values for non-null objects. MapObject supports built-in scalar fields. Matrix supplies the element type for `[[T!]!]!` outputs.
- Scalar and Enum check that the pointer type implements UnmarshalGQL. The generic
  constraint checks MarshalGQL at compile time.
- ScalarFunc checks the inferred or explicit Go type, rejects pointer types
  and literal nil codecs, and checks overrides against the built-in Go types.
  Scalar and Enum check applied directives using the input directive rules.
  ScalarFunc does this only for enums. Generator directives such as
  `@goModel` need no registration.
  A codec obtained dynamically is also checked for nil at startup.

Dynamic bindings suppress checks that depend on a complete registration
list. Embedded variables that are reassigned or addressed, glob patterns,
imported SDL variables and dynamic schemas are outside the automatic vet
check. Both checkers use the runtime subgraph parser for MustNewFederatedSchema
and MustNewFederatedSchemaFor. Router-provided fields need no registration.

- Entity accepts a single resolvable ID! or String! key. InterfaceEntity
  requires one ID! key.
- EntityKeys accepts direct Key calls with constant field sets. Each
  resolvable key must have one lookup. Nested paths map to concatenated
  exported Go names. For example, `shop { id } code` maps to ShopID and Code.
  Keys may be registered in any order. Fields within a key use SDL order.
- EntityBatch checks exported fields, scalar types and the presence of a
  complete flat key. Additional preloaded fields are allowed. A partial
  representation that omits all complete keys now fails at startup.
- Entity and EntityKeys validate the selection and top-level @external
  marker of preloaded @requires fields. Use execution tests for the actual
  representation data and computed batch fields.

The checker follows these registrations through static binding helpers,
including imported ones. Passing a dynamic lookup or expanding a slice
of EntityLookup values still requires startup validation. The standalone
checker reports incomplete registration lists.
The analyzer adds no dependency to request handling.

## Check SDL supplied by another package or a file

When a constructor takes SDL as a parameter, pass the file and the package
containing the direct `runtime.MustNewExecutableSchema` call to the standalone
checker. For the catalog example, run from the repository root:

```sh
go build -o /tmp/gqlgencheck ./graphql/runtime/cmd/gqlgencheck
cd _examples
/tmp/gqlgencheck check -schema zerocodegen/schema.graphql ./zerocodegen/internal/catalog
```

The command reads the SDL on each invocation, even when the Go package is
cached. It uses the same type checks as the vet analyzer without running the
server. Repeat `-schema` for each file in startup order. The checker validates
the combined schema and preserves file names in parser diagnostics. This also
works with federated schemas.

The large-project-structure example reuses the existing models and resolvers
from three modules. From the repository root, after building the checker above,
run the following commands. Omit `GQLGEN_RUNTIME=1` to use the generated schema.

```sh
cd _examples/large-project-structure/main
/tmp/gqlgencheck check -schema ../shared/schema.graphqls \
  -schema graph/schema.graphqls -schema ../integration/schema.graphqls \
  -func newRuntimeSchema .
go test -run TestComposedSchema .
GQLGEN_RUNTIME=1 go run .
```

Specify one package. If it contains multiple constructors, use
`-func NewSchema` before the package argument to select one. A missing or
ambiguous call, invalid SDL, incompatible registrations or dynamic binding
lists produce a nonzero exit status. Use constant names and either direct
bindings or [registration groups](#organize-large-schemas).

## Migrating a list query

The [catalog example](../../_examples/zerocodegen) separates embedded SDL
from typed registrations so an SDL-only edit can reuse the compiled binding
package. It also shows how to load an external file at startup with `-schema`
during development. The HTTP tests exercise both paths.

Replace the single-list constructors with an explicit Object and Query.
Use an empty struct for no arguments. For the [nested fixture](internal/nested/schema.graphql),
wrap the existing resolver to unpack its argument and register the input.

```go
type UsersArgs struct{ Filter Filter }

es := runtime.MustNewExecutableSchema(sdl,
    runtime.Input[Filter]("Filter"),
    runtime.Object[User]("User"),
    runtime.Object[Profile]("Profile"),
    runtime.Query("users", func(ctx context.Context, a UsersArgs) ([]*User, error) {
        return r.Users(ctx, a.Filter)
    }),
    runtime.Field("User", "label", r.Label),
)
```

Register objects before their field resolvers. Field takes one required
built-in scalar and returns a non-null built-in scalar. Invalid registrations
can panic at startup.

## Additional bindings

Use these with MustNewExecutableSchema. The generated code in the test
fixtures is used only as a reference for response and cost comparisons.

| API | Supported behavior |
| --- | --- |
| Interface[I], Union[I] | Register a Go interface and use Object for each concrete model. Every possible type must have a distinct model and implement I. |
| InputField | Register a setter with signature func(context.Context, *Parent, V) error alongside Input[Parent]. V is the decoded input field type. The model can store a different representation. |
| ComputedMethod | Bind an argument-free model method with signature func(*Parent) (R, error). Field middleware sees IsMethod set. |
| Method | Bind a model method with signature func(*Parent, A) R. A and R must be non-null built-in scalars. Field middleware sees IsMethod set and IsResolver clear. |
| CallArgumentDirectivesWithNull() | Run argument directives on absent arguments, matching the generator option of the same name. |
| StoredField(parent, name) | Explicitly read a model field with GraphQL arguments. Arguments do not affect the returned value. |
| Enum[T] | Same Go interfaces as Scalar. The implementation must validate enum values. |
| EnumValues | Map enum names to Go values using the configured String codec. |
| Scalar[T] | T implements graphql.Marshaler and *T implements graphql.Unmarshaler. Nullable references use *T. |
| Directive | Bind a directive on FIELD_DEFINITION, ARGUMENT_DEFINITION, INPUT_FIELD_DEFINITION or INPUT_OBJECT. The function receives context, parent, graphql.Resolver and a typed argument struct. Use struct{} for no arguments. |
| Batch | Bind an argument-free field with a function taking []*Parent and returning one result per parent. Direct lists of parents require non-null elements. Derived interface and union lists group batch parents by concrete type and preserve original response indices. When the selection cannot include a batch field, the runtime skips creating those groups. Named fragment spreads conservatively retain grouping. |
| Resolver, ModelMethod | Bind fields with typed argument structs. ModelMethod uses Go parameter order and preserves method metadata. |
| Getter | Select a getter and optional presence method for a discovered field. |
| EventStream[T] | Receive graphql.Event[T] from a discovered subscription and propagate its context. |
| PointerScalar[T] | Bind a custom scalar with a marshal function taking *T and a decoder returning *T. |
| OptionalString | Bind a method returning (string, bool) to a nullable string. |
| ValueObject[T] | Use T for non-null objects and []T for lists of non-null objects. |
| MapObject[M] | Read built-in scalar fields from a named map with string keys and any values. |
| QueryReference[T], BatchQueryReference[T] | Execute a nested selection on the query root. Use the batch variant for the resolver metadata of `@goField(batch: true)`. |
| ScalarFunc | Register marshal and unmarshal functions for custom scalars, enums and named string IDs, or override built-in scalar codecs, including introspection. |
| Matrix | Register a non-null two-dimensional scalar list with non-null rows and elements. |
| BatchArg | Bind a batch resolver with one typed argument shared by the batch. |
| ExecutableDirective | Bind a directive on FIELD, QUERY, MUTATION or SUBSCRIPTION. |
| MissingDirective | Preserve execution-time errors for an explicitly unimplemented directive. |
| Complexity | Supply a pointer to a struct containing per-object field complexity functions. |
| MustLinkSchema, ValidationSchema | Link a parsed execution schema after applying a schema mutator. Use a separate source schema for validation and introspection. |
| Subscription | Use the same argument struct convention as Query. The resolver returns a receive-only channel and error. |
| EventSubscription | Bind a field marked `@subscriptionContext` to a resolver returning `(<-chan graphql.Event[T], error)`. |

Declare `directive @subscriptionContext on FIELD_DEFINITION` in the SDL.
Derive each event context from the resolver context so response middleware
retains request values. A nil event context falls back to the iteration
context. Plain and marked fields can share one subscription root.

See [abstract types and directives](abstract_test.go), [batch resolution](batch_test.go)
and [subscription tests](subscription_test.go). Directives on objects and interfaces wrap fields whose
declared result has that type, including lists. Explicit registration applies directives on
an operation root to each root field. Resolvers follows generated functions
and skips directives declared on the operation root itself. **With Resolvers,
`type Query @auth` does not enforce authorization.** Apply `@auth` to the
individual fields. gqlgencheck warns about root directives in static
Resolvers calls, including directives with null arguments.
With Directives, a missing or nil function produces the generated
“directive … is not implemented” error on use. With explicit directive
registration, a missing field directive fails schema construction unless
registered with MissingDirective. The analyzer checks
a subset of these bindings. Use startup linking and execution tests for the
advanced bindings and dynamically transformed schemas.

## Reusing existing Go models

Use `runtime.ScalarFunc("Int", graphql.MarshalInt32, graphql.UnmarshalInt32)`
for Go `int32` or `runtime.ScalarFunc("Int", graphql.MarshalInt64, graphql.UnmarshalInt64)`
for Go `int64`. Match nullable arguments with `*int32` or `*int64`, respectively. The default Go type remains `int`. This option changes the Go binding
and leaves GraphQL validation in place.

A named string type without codec methods works the same way. ScalarFunc binds
it to ID, a custom scalar or an enum:

```go
runtime.ScalarFunc("ID",
    func(id model.ID) graphql.Marshaler { return graphql.MarshalString(string(id)) },
    func(v any) (model.ID, error) { s, err := graphql.UnmarshalString(v); return model.ID(s), err },
)
```

Stored fields, input fields and results of Query, Mutation, Resolver,
ModelMethod, Computed and ComputedMethod can also use another type. As in the
generator, any type with both `MarshalGQL` and `UnmarshalGQL` fits a scalar or
enum. Stored and input fields can differ from the registered type in a pointer:
a nullable String can be a `string`, and a required input object can be the
`*T` that gqlgen's model generator writes. A value stores null as its zero value.

To pin a field-specific type, declare `@goField(type: String) on FIELD_DEFINITION | INPUT_FIELD_DEFINITION`
as a directive in the SDL. For example, `id: ID! @goField(type: "example.org/app/model.OrderID")`
describes a named field type. A leading `*` describes a pointer.
Like the generator, both explicit bindings and Resolvers use the existing
model field type. A conflicting annotation alone no longer fails startup
even with explicit Object or Input. Run gqlgencheck to detect disagreement. With `forceResolver`, the type only
shapes the generated model. A named slice can handle the entire list. The
annotation does not load Go packages. Register the model through `Object` or
`Input` as usual.

Older generated servers may return a generic message for a null result at a
non-null field. The runtime reports the field and cause. If clients rely on the
old message, use an error presenter that matches `graphql.ErrInvalidNull` and
preserves the response path. See [the migration tests](schema_binding_test.go).

## Options from gqlgen.yml

The runtime does not read `gqlgen.yml`. Options that affect execution have a
binding with the same meaning. The [option tests](options_test.go) compare
them with code generated from a [configuration](internal/options/gqlgen.yml).

```go
es := runtime.MustNewExecutableSchema(sdl,
    runtime.WorkerLimit(1000),
    runtime.StructTag("gqlgen"),
    runtime.SkipDirective("publish"),
    runtime.Object[Account]("Account"),
    runtime.FieldName("Account", "owner", "OwnerName"),
    // ...
)
```

| Option | Runtime equivalent |
| --- | --- |
| `schema` | SDL passed to the constructor. Expand globs in the application |
| `autobind`, `models.*.model` | Object, Input, Scalar, ScalarFunc, Enum, Interface, Union |
| `models.*.fields.*.fieldName`, `@goField(name:)` | FieldName or the directive. FieldName takes precedence |
| `models.*.fields.*.resolver`, `@goField(forceResolver:)` | Resolver, Field, Computed or Batch. The directive requires one |
| `models.*.fields.*.batch`, `@goField(batch:)` | Batch for no arguments, BatchArg for one, BatchQueryReference for a nested query root |
| `struct_tag` | StructTag. Tags take precedence over field names |
| `directives.*.skip_runtime` | SkipDirective |
| `exec.worker_limit` | WorkerLimit |
| `omit_panic_handler` | OmitPanicHandler |
| `call_argument_directives_with_null` | CallArgumentDirectivesWithNull |
| `omit_complexity` | Leave out Complexity |
| `nullable_input_omittable` | graphql.Omittable for nullable built-in scalars. Resolvers also supports nullable custom scalars and enums. |
| `use_function_syntax_for_execution_context`, layouts, file names, `model` and `resolver` sections, JSON tags | None. They only shape generated code |

Names match without regard to case, then without underscores, so
`created_at` maps to CreatedAt in models, arguments and entity keys. For promoted
output fields, supply the exact Go name with FieldName. Promoted input
fields are unsupported. Register methods with ModelMethod or ComputedMethod.
`@goField(batch: true)` requires a batch binding on the concrete object,
including federation entities, even with `forceResolver: false`. Interface
annotations do not propagate to implementations. The runtime rejects
`batch: true` on input fields and operation roots. The generator skips SDL
annotations on roots but rejects explicit batch configuration there.
With `batch: false` or no batch annotation, normal
binding rules apply and explicit batch bindings still work. The runtime
does not read `gqlgen.yml`. The Resolvers adapter recognizes the slice of parents in a
generated batch signature.

The generator honors `@goField(autoBindGetterHaser:)` and
`autobind_getter_haser`. For manual discovery, use Getter to specify the
method and optional presence check.
When linking SDL manually, the runtime ignores `@goModel`, `@goExtraField`,
`@goTag` and `@goEnum`. Supply EnumValues for mapped enums.

## Manual federation experiment

The following subset applies only to manually registered schemas.

MustNewFederatedSchema accepts a Query type and object entities. Use Entity
for one required ID or String key. The binding also registers the model.

```go
es := runtime.MustNewFederatedSchema(sdl,
    runtime.Entity("Product", r.FindProductByID),
    runtime.Query("count", r.Count),
)
```

For multiple or compound keys, register one typed lookup per @key. The
first complete key in SDL order wins. Nested paths map to a Go field by
concatenating the names, ignoring case. For example, given
`@key(fields: "hello { name } foo") @key(fields: "bar")`:

```go
type Compound struct { HelloName, Foo string }
type ByBar struct { Bar int }

world := runtime.EntityKeys("World",
    runtime.Key("bar", func(ctx context.Context, k ByBar) (*World, error) {
        return r.FindWorldByBar(ctx, k.Bar)
    }),
    runtime.Key("hello { name } foo", func(ctx context.Context, k Compound) (*World, error) {
        return r.FindWorldByHelloNameAndFoo(ctx, k.HelloName, k.Foo)
    }),
)
```

Pass world to MustNewFederatedSchema. The prototype accepts Federation 2
@link declarations with string imports and aliases for @key, @requires
and @external. For example, `import: [{name: "@key", as: "@identity"}]`
lets a type use `@identity(fields: "id")`. Only the execution schema uses
canonical directive names. The router still receives the original SDL. Key leaves
must be non-null built-in scalars. For @requires, mark the top-level field @external.
Nested selections such as `dimensions { width height }` can traverse Go
structs and pointers to structs. The linker checks scalar leaves and the
resolver copies only the affected paths, preserving shared cached models. Computed binds an argument-free resolver to that copy.

The service exposes the original SDL when introspection is enabled.
EntityBatch groups representations by type and maps individual errors to
the original list indices. InterfaceEntity accepts a single ID key.
MustNewFederatedSchemaFor selects the entity interface visible to middleware.
See the [router fixture](../../codegen/testserver/tablemode/runtime_federation_test.go)
for preloaded and computed requirements. Keys with `resolvable: false` do not require
a lookup. Register reference-only models with Object. When no object has
a resolvable key, the router exposes only _service. The linker parses the
application SDL once and merges the router definitions before validation.
Namespace aliases and other Federation directives are outside this subset.

## Request coverage

The randomized tests compare Functions, Table and explicit runtime on 3,000 main seeds
and 300 seeds for each of 13 other schemas. Each failing subtest names
the seed. Run `go test ./codegen/testserver/tablemode -run '^TestRandomRequests'`
to reproduce the 6,900 comparisons.

The [shared test suite](../../codegen/testserver/tablemode/equivalence_test.go)
runs every request in Functions, Table, explicit runtime and Resolvers modes.
They use shared SDL definitions, resolver implementations, middleware recorder and
response checks. Each runtime configuration compares the complete recording against
Functions, including errors, paths, complexity and batch calls.

| Fixture | Requests | Runtime comparison |
| --- | ---: | --- |
| Mutation only, including a non-root type called Query | 4 | Pass |
| Method using the same argument twice | 1 | Pass |
| Input directive errors with colliding package names | 1 | Pass |
| Argument directives on missing and present arguments | 2 | Pass |
| Nested batch fields | 2 | Pass |
| Mixed concrete batch parents from two SDL files | 2 | Pass |
| Schema override and plugin-modified schema | 5 | Pass |
| Introspection directives and custom built-in scalar bindings | 5 | Pass |
| Router federation requests | 9 | Pass |
| Product connections and value-slice batching | 3 | Pass |
| Main test server | 83 | Pass |

All 117 requests passed with manual runtime bindings. The generated runtime
adapter runs the same requests, including the nine federation requests.
TestTableModeMatchesFunctionsMode covers 83
requests on the [main server](../../codegen/testserver/tablemode/runtime_main_test.go).
It runs the same guard plugin as the generator and implements @goField and
@goModel options through explicit Go registrations. TestOtherSchemas covers
34 requests across 14 fixtures. The count excludes separate runtime tests,
randomized inputs, generator tests and performance benchmarks.

```sh
go test -v -count=1 ./codegen/testserver/tablemode -run '^Test(OtherSchemas|RuntimeOtherSchemas|TableModeMatchesFunctionsMode)$'
```

## Measure the shared requests

BenchmarkSharedRequests uses the same 117 cases as the equivalence tests.
It times operation creation, validation, complexity checks, dispatch and
all responses, including subscription events and deferred fragments.
The timer excludes schema construction, transport decoding and the test
recorder. Expected errors and the removed-field panic stay in the suite.
For each run, rotate which mode starts each request.
The benchmark is skipped unless GQLGEN_BENCH_FIRST is set.

```sh
for first in functions table runtime; do
  GQLGEN_BENCH_FIRST="$first" go test ./codegen/testserver/tablemode \
    -run '^$' -bench '^BenchmarkSharedRequests$' -benchmem -cpu 4 \
    -benchtime=50ms > "/tmp/requests-$first.txt"
done
go test ./codegen/testserver/tablemode -run '^$' \
  -bench '^BenchmarkNewExecutableSchema$' -benchmem -cpu 4
```

Use the short runs to find cases to profile. Repeat individual requests
with longer samples before drawing timing conclusions. Compare allocated
bytes and allocation counts per operation separately from resident memory.
The constructor benchmark excludes package initialization. Functions and
Table parse the generated SDL at package initialization. The runtime
fixture parses both source and execution schemas during construction.

## Reproduce the comparison

To measure schema linking without parsing SDL or serving requests, use
400 query fields and 400 mutation fields registered in reverse order.

```sh
go test ./graphql/runtime -run '^$' -bench '^BenchmarkWideRootLink$' -cpu 1 -benchmem -count=10
```

To isolate root argument conversion, compare direct type assertions with the
runtime adapter using the same parsed ID and optional input object. Both
paths call the same typed resolver. This excludes parsing, input coercion,
execution middleware and serialization.

```sh
go test ./graphql/runtime -run '^$' -bench '^BenchmarkArgumentResolver$' -benchmem -count=10
```

The tests use the generated baselines in internal/ and the batchglobal test server.
Both modes use the same models, in-memory data and requests. Each iteration includes operation creation, dispatch and response
serialization. Schema construction is outside the timer.

```sh
go test ./graphql/runtime -bench 'Benchmark(List|ListArguments|Nested|Operations|Abstract|Batch|Subscription|Entities|EntityKeys)' -benchmem -benchtime=250ms -count=10 > /tmp/list.txt
benchstat -col /mode /tmp/list.txt
for mode in table runtime; do
  go test ./graphql/runtime -bench "BenchmarkList/1000/mode=$mode" -benchtime=5s \
    -o "/tmp/$mode.test" -cpuprofile "/tmp/$mode.prof"
  go tool pprof -top "/tmp/$mode.test" "/tmp/$mode.prof"
done
```

## Measure nested lists

```sh
go test ./graphql/runtime -run '^$' -bench '^Benchmark(NestedLists|ArgumentResolver)$' -cpu 1 -benchmem -count 8
```

The link benchmark constructs an executor and a schema per iteration.
Table reuses initialized tables. Runtime parses the SDL and links bindings.
Neither includes process startup. The request benchmarks reuse the executors
and pass one or 32 rows of 16 values through the same matrix query. The
argument microbenchmark compares direct field assignment with the pooled
runtime decoder, including its reflective assignments.

## Measure registration build cost

Large schemas can put thousands of binding calls in a single function.
Inlining the closure constructors at each call site increases compiler work.
The non-generic helpers for Object, Input, StoredField and root fields use
`//go:noinline` during registration. Resolver execution is unchanged.

The following macOS example builds a **compile-only test fixture** with
1,600 objects, 1,100 inputs, 400 queries and 275 mutations. It includes model
declarations in the measured package and requires no SDL. Use it to compare
compiler changes on the same machine. Application code does not run this tool.

```sh
work=$(mktemp -d)
go run ./graphql/runtime/testdata/buildbench > "$work/fixture.go"
go build -o "$work/fixture.a" "$work/fixture.go"
for i in 1 2 3; do
  /usr/bin/time -l go build \
    "-gcflags=command-line-arguments=-trimpath=$work/run-$i" \
    -o "$work/fixture.a" "$work/fixture.go"
done
```

To measure the same models with registrations split across functions,
repeat the commands with `-group-size 64` after `./graphql/runtime/testdata/buildbench`.
Each helper returns at most 64 bindings. The constructor combines those groups
with `slices.Concat`. Keep the output path and compiler flags consistent.

The first build warms dependencies. Varying the trim path forces each timed
build to recompile just the fixture. Compare median elapsed time and maximum
resident set size. On Linux use `/usr/bin/time -v` and check the RSS units.
