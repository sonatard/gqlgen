### Selection example

The server links the embedded SDL to the existing Event interface, Post and
Like models, Time scalar and Events resolver in [runtime.go](runtime.go).
This is an incremental migration. The example still uses the generated Go
models and keeps the generated executable schema for comparison. The tests
exercise the same selection and fragment query through both constructors.

From this directory, run the tests or start the server.

```sh
go test ./...
go run ./server
```

Open http://localhost:8086 in your browser. For an application with
handwritten models and no generated files, see [zerocodegen](../zerocodegen).
