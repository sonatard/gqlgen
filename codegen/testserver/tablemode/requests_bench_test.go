package tablemode_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/functions"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/table"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/99designs/gqlgen/graphql/handler/extension"
)

// BenchmarkRequests compares the two generated modes. Keep common paths individually
// comparable and measure the remaining cases as one operation per mode. Benchgate
// warms up each subbenchmark for a second before its measured rounds.
// Set GQLGEN_BENCH_ALL_REQUESTS to measure each request separately.
func BenchmarkRequests(b *testing.B) {
	modes := []struct {
		name string
		exec *executor.Executor
	}{
		{"functions", benchExecutor(functions.NewSchema())},
		{"table", benchExecutor(table.NewSchema())},
	}
	// The mode that runs second may gain or lose from the state the first one leaves,
	// such as the heap, so the order can be reversed to check for that.
	if os.Getenv("GQLGEN_BENCH_TABLE_FIRST") != "" {
		slices.Reverse(modes)
	}
	run := func(name string, batch ...*graphql.RawParams) {
		b.Run(name, func(b *testing.B) {
			for _, mode := range modes {
				b.Run(mode.name, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						for _, params := range batch {
							benchRequest(mode.exec, params)
						}
					}
				})
			}
		})
	}
	all := os.Getenv("GQLGEN_BENCH_ALL_REQUESTS") != ""
	var mixed []*graphql.RawParams
	for _, req := range requests {
		params := benchParams(b, req)
		ctx := graphql.StartOperationTrace(context.Background())
		opCtx, errs := modes[0].exec.CreateOperationContext(ctx, params)
		if errs == nil && opCtx.Operation.Operation == ast.Subscription {
			continue
		}
		// Some requests panic outside the resolvers on purpose, which the executor does
		// not recover.
		if panics(modes[0].exec, params) || panics(modes[1].exec, params) {
			continue
		}
		if all {
			run(req.name, params)
			continue
		}
		switch req.name {
		case "characters", "union", "variables and custom scalars",
			"input with defaults, nesting and directives", "list of inputs",
			"null propagation", "field and object directives", "mutation",
			"defer", "full introspection", "complexity uses the arguments", "batch resolvers":
			run(req.name, params)
		default:
			mixed = append(mixed, params)
		}
	}
	if len(mixed) > 0 {
		run("mixed", mixed...)
	}
}

// benchExecutor returns an executor of es with the extensions that every request of the
// equivalence tests has, and a recover function that does not print the stack of the
// panics that some requests cause.
func benchExecutor(es graphql.ExecutableSchema) *executor.Executor {
	exec := executor.New(es)
	exec.Use(extension.Introspection{})
	exec.SetRecoverFunc(func(ctx context.Context, err any) error {
		return gqlerror.Errorf("internal system error")
	})
	return exec
}

// benchParams returns the parameters of req, with its variables decoded from JSON as the
// HTTP transports decode them.
func benchParams(b *testing.B, req request) *graphql.RawParams {
	var variables map[string]any
	if req.variables != nil {
		buf, err := json.Marshal(req.variables)
		if err != nil {
			b.Fatal(err)
		}
		d := json.NewDecoder(bytes.NewReader(buf))
		d.UseNumber()
		if err := d.Decode(&variables); err != nil {
			b.Fatal(err)
		}
	}
	return &graphql.RawParams{
		Query:         req.query,
		Variables:     variables,
		OperationName: req.operationName,
	}
}

// panics reports whether running the request panics.
func panics(exec *executor.Executor, params *graphql.RawParams) (res bool) {
	defer func() {
		if recover() != nil {
			res = true
		}
	}()
	benchRequest(exec, params)
	return false
}

// benchRequest runs one request and reads all of its responses, the deferred ones too.
func benchRequest(exec *executor.Executor, params *graphql.RawParams) {
	ctx := graphql.StartOperationTrace(context.Background())
	opCtx, errs := exec.CreateOperationContext(ctx, params)
	if errs != nil {
		exec.DispatchError(graphql.WithOperationContext(ctx, opCtx), errs)
		return
	}
	handler, ctx := exec.DispatchOperation(ctx, opCtx)
	for resp := handler(ctx); resp != nil; resp = handler(ctx) {
		if resp.HasNext == nil || !*resp.HasNext {
			return
		}
	}
}

// BenchmarkSharedRequests measures all requests in the two equivalence suites.
// It includes parsing, validation, complexity, execution and draining the stream.
// Schema setup, JSON decoding and the equivalence recorder are outside the timer.
// It runs only when GQLGEN_BENCH_FIRST names the starting mode: its 351 benchmarks
// would take most of the time of a run of the whole module, as in CI, where
// BenchmarkRequests already covers the generated modes.
func BenchmarkSharedRequests(b *testing.B) {
	if os.Getenv("GQLGEN_BENCH_FIRST") == "" {
		b.Skip("set GQLGEN_BENCH_FIRST to functions, table or runtime")
	}
	suites := append([]requestSuite{
		{
			name:          "main",
			functions:     functions.NewSchema,
			table:         table.NewSchema,
			runtimeSchema: mainRuntime,
			requests:      requests,
		},
	}, otherSchemas(b)...)
	for _, suite := range suites {
		b.Run(suite.name, func(b *testing.B) {
			modes := []struct {
				name   string
				schema graphql.ExecutableSchema
			}{
				{
					"functions",
					suite.functions(),
				},
				{"table", suite.table()},
				{"runtime", suite.runtimeSchema()},
			}
			// Rotate the starting mode across runs to balance order effects.
			switch os.Getenv("GQLGEN_BENCH_FIRST") {
			case "functions":
			case "table":
				modes[0], modes[1], modes[2] = modes[1], modes[2], modes[0]
			case "runtime":
				modes[0], modes[1], modes[2] = modes[2], modes[0], modes[1]
			default:
				b.Fatal("GQLGEN_BENCH_FIRST must be functions, table or runtime")
			}
			for _, req := range suite.requests {
				b.Run(req.name, func(b *testing.B) {
					for _, mode := range modes {
						b.Run(mode.name, func(b *testing.B) {
							benchmarkSharedRequest(b, mode.schema, req)
						})
					}
				})
			}
		})
	}
}

// The plugin removes a field that is still present in the validation schema.
func benchRemovedField(b *testing.B, exec *executor.Executor, params *graphql.RawParams) {
	defer func() {
		if v := recover(); v == nil || !strings.Contains(fmt.Sprint(v), "unknown field") {
			b.Fatalf("expected unknown field panic, got %v", v)
		}
	}()
	benchAllResponses(exec, params)
}

func benchAllResponses(exec *executor.Executor, params *graphql.RawParams) {
	ctx := graphql.StartOperationTrace(context.Background())
	op, errs := exec.CreateOperationContext(ctx, params)
	if errs != nil {
		exec.DispatchError(graphql.WithOperationContext(ctx, op), errs)
		return
	}
	handler, ctx := exec.DispatchOperation(ctx, op)
	for handler(ctx) != nil {
	}
}

func benchmarkSharedRequest(b *testing.B, schema graphql.ExecutableSchema, req request) {
	exec := executor.New(schema)
	if !req.noIntrospection {
		exec.Use(extension.Introspection{})
	}
	limit := req.complexityLimit
	if limit == 0 {
		limit = math.MaxInt32
	}
	exec.Use(extension.FixedComplexityLimit(limit))
	exec.SetRecoverFunc(
		func(context.Context, any) error { return gqlerror.Errorf("internal system error") },
	)
	if req.withoutFieldContext != "" {
		exec.AroundFields(func(ctx context.Context, next graphql.Resolver) (any, error) {
			if graphql.GetFieldContext(ctx).Field.Name == req.withoutFieldContext {
				ctx = graphql.WithResponseContext(
					graphql.WithOperationContext(
						context.Background(),
						graphql.GetOperationContext(ctx),
					),
					graphql.DefaultErrorPresenter,
					graphql.DefaultRecover,
				)
			}
			return next(ctx)
		})
	}
	params := benchParams(b, req)
	b.ReportAllocs()
	for b.Loop() {
		if req.name == "field that a plugin removed" {
			benchRemovedField(b, exec, params)
		} else {
			benchAllResponses(exec, params)
		}
	}
}
