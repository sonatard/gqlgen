# Zero-codegen experiment

Build execution tables from SDL, Go models and typed resolver registrations at
startup. The application needs no generated files. The root query returns a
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
non-null scalar. Invalid registrations can panic at startup. Multiple root
fields, custom directives and complexity callbacks remain outside the experiment.

## Reproduce the comparison

The generated baselines live in internal/table and internal/nested and are only imported by tests.
Both modes use the same SDL, the same User model, resolver method, in-memory data
and query. Each iteration includes operation creation, dispatch and response
serialization. Schema construction is outside the timer.

```sh
go test ./graphql/runtime -bench 'Benchmark(List|Nested)' -benchmem -benchtime=250ms -count=10 > /tmp/list.txt
benchstat -col /mode /tmp/list.txt
for mode in table runtime; do
  go test ./graphql/runtime -bench "BenchmarkList/1000/mode=$mode" -benchtime=5s \
    -o "/tmp/$mode.test" -cpuprofile "/tmp/$mode.prof"
  go tool pprof -top "/tmp/$mode.test" "/tmp/$mode.prof"
done
```
