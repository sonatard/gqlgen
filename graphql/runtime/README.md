# Zero-codegen experiment

Build execution tables from SDL, Go models and typed resolver registrations at
startup. The application needs no generated files. Use MustNewExecutableSchema
for multiple query and mutation fields. Match exported argument fields by
name, ignoring case. Use struct{} for a field without arguments.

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

Register every root field in the SDL. A nullable scalar argument maps to a
pointer. For a nullable scalar inside a flat input object, use Omittable to
distinguish an absent field from an explicit null. See the
[operation tests](operations_test.go) for a complete example.

The linker checks the argument struct and caches field positions. Each call
copies parsed values into a temporary struct using reflect.Value.Set and
passes it by value to a typed function. The scratch struct is cleared before
reuse. No resolver uses reflect.Call.

## Single list query

The original convenience constructors infer the element type of a single
non-null list of non-null objects.

```go
type User struct{ ID, Name string }

es := runtime.MustListQuery(
    "type Query { users: [User!]! } type User { id: ID! name: String! }",
    "users",
    func(context.Context) ([]*User, error) {
        return []*User{{ID: "1", Name: "Alice"}}, nil
    },
)
```

For a query with one required argument, use MustListQueryWithArg. The
argument can be a built-in scalar or a flat input struct. For example,
given the [nested fixture](internal/nested/schema.graphql) and methods
Users(context.Context, Filter) ([]*User, error) and
Label(context.Context, *User, string) (string, error), register the models
and field resolver once.

```go
es := runtime.MustListQueryWithArg(sdl, "users", r.Users,
    runtime.Object[Profile]("Profile"),
    runtime.Field("User", "label", r.Label),
)
```

The root element type is inferred. Register other objects before their field
resolvers. Field currently takes one required built-in scalar and returns a
non-null scalar. Invalid registrations can panic at startup. Subscriptions, list arguments,
custom directives and complexity callbacks remain outside the experiment.

## Reproduce the comparison

The generated baselines live in internal/table, internal/nested and internal/operations and are only imported by tests.
Both modes use the same SDL, the same User model, resolver method, in-memory data
and query. Each iteration includes operation creation, dispatch and response
serialization. Schema construction is outside the timer.

```sh
go test ./graphql/runtime -bench 'Benchmark(List|Nested|Operations)' -benchmem -benchtime=250ms -count=10 > /tmp/list.txt
benchstat -col /mode /tmp/list.txt
for mode in table runtime; do
  go test ./graphql/runtime -bench "BenchmarkList/1000/mode=$mode" -benchtime=5s \
    -o "/tmp/$mode.test" -cpuprofile "/tmp/$mode.prof"
  go tool pprof -top "/tmp/$mode.test" "/tmp/$mode.prof"
done
```
