# Search a catalog without generating Go code

Run `go run ./zerocodegen` from the `_examples` directory. In a second terminal:

```sh
curl http://127.0.0.1:8080/ -H 'Content-Type: application/json' \
  -d '{"query":"{ books(filter: {prefix: \"Go\"}) { id title } }"}'
```

The server embeds the SDL and constructs the executable schema once. The
query returns the first book. An empty filter uses the defaults in the SDL.
This local example only enables POST.

## Edit the schema during development

From `_examples`, build once and point the binary at a working copy:

```sh
work=$(mktemp -d)
go build -o "$work/catalog" ./zerocodegen
cp zerocodegen/schema.graphql "$work/dev.graphql"
"$work/catalog" -schema "$work/dev.graphql"
```

Change the default limit in the copy from 10 to 1. Stop the process and
repeat the last command. This query now returns only the first book:

```sh
curl http://127.0.0.1:8080/ -H 'Content-Type: application/json' \
  -d '{"query":"{ books(filter: {}) { id title } }"}'
```

The server reads the file once at startup. An unreadable path stops startup.
The schema constructor checks bindings and panics on invalid SDL or incompatible
registrations. Rebuild if a change requires new Go fields or resolvers.

## Build a standalone server

Omit `-schema` to use the SDL embedded in the binary. The main package owns
`schema.graphql`, while [internal/catalog](internal/catalog/catalog.go) owns the
models and typed registrations. After an SDL-only edit, Go can reuse the compiled
catalog package when rebuilding the binary.

## Check the schema before startup

Build the checker from the repository root, then run it in this module:

```sh
go build -o /tmp/gqlgencheck ./graphql/runtime/cmd/gqlgencheck
cd _examples
/tmp/gqlgencheck check -schema zerocodegen/schema.graphql ./zerocodegen/internal/catalog
go test ./zerocodegen/...
```

For the development copy, use `-schema "$work/dev.graphql"` instead.
The checker reads that file on every run. It reports mismatches at the Go
source location and exits with an error. The HTTP tests exercise both startup
paths. The automatic vet analyzer alone cannot infer which SDL the main
package passes to the catalog constructor.

## Migrate an existing list resolver

1. Keep the SDL. Move the model and input structs you need into your own package.
2. Replace the generated constructor with `runtime.MustNewExecutableSchema`.
   Register each object and input once. Include every root field in the SDL.
3. Wrap positional resolver arguments in a struct whose exported field names
   match the GraphQL arguments. Use `struct{}` for no arguments.
4. Pass the result to your existing handler. Compare responses and errors for
   representative operations before removing the generated package.

See the [runtime guide](../../graphql/runtime/README.md) for supported bindings,
limitations and static checks.
