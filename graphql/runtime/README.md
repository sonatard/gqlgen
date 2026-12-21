# Zero-codegen experiment

Build the same execution tables as table mode from SDL, Go models and typed
resolver registrations at startup. Keep the experiment scoped to queries
returning lists of objects with scalar fields. Compare response bytes and
request costs with table mode, excluding schema construction. Check whether
additional allocations grow with the list length.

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

The constructor panics on invalid bindings. This prototype only covers one
argument-free root field returning a non-null list of non-null objects with
direct scalar fields. Custom directives and complexity callbacks are outside
the experiment.

Run `go test ./graphql/runtime -bench BenchmarkList -benchmem -count=5`.
Both executors receive the same in-memory users and selection. The generated
batchglobal fixture also prepares batch parents for an unselected posts
field, so the benchmark cannot isolate resolver dispatch overhead.
