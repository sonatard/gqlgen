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

## Reproduce the comparison

The generated baseline lives in internal/table and is only imported by tests.
Both modes use its SDL, the same User model, resolver method, in-memory data
and query. Each iteration includes operation creation, dispatch and response
serialization. Schema construction is outside the timer.

```sh
go test ./graphql/runtime -bench BenchmarkList -benchmem -benchtime=250ms -count=10 > /tmp/list.txt
benchstat -col /mode /tmp/list.txt
for mode in table runtime; do
  go test ./graphql/runtime -bench "BenchmarkList/1000/mode=$mode" -benchtime=5s \
    -o "/tmp/$mode.test" -cpuprofile "/tmp/$mode.prof"
  go tool pprof -top "/tmp/$mode.test" "/tmp/$mode.prof"
done
```
