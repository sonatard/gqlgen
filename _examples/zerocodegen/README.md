# Search a catalog without generating Go code

Run `go run ./zerocodegen` from the `_examples` directory. In a second terminal:

```sh
curl http://127.0.0.1:8080/ -H 'Content-Type: application/json' \
  -d '{"query":"{ books(filter: {prefix: \"Go\"}) { id title } }"}'
```

The server embeds the SDL and constructs the executable schema once. The
query returns the first book. An empty filter uses the defaults in the SDL.
This local example only enables POST.

To migrate an existing list resolver:

1. Keep the SDL. Move the model and input structs you need into your own package.
2. Replace the generated constructor with `runtime.MustNewExecutableSchema`.
   Register each object and input once. Include every root field in the SDL.
3. Wrap positional resolver arguments in a struct whose exported field names
   match the GraphQL arguments. Use `struct{}` for no arguments.
4. Pass the result to your existing handler. Compare responses and errors for
   representative operations before removing the generated package.

See the [runtime guide](../../graphql/runtime/README.md) for supported bindings,
limitations and static checks.
