# Equivalence of selected table operations

These Lean models cover four operations. The correspondence between each
model and the Go code requires manual review. The proofs assume pure decoders
and do not cover callback effects, concurrency, or complete GraphQL responses.

## What the proofs establish

- [Readers.lean](Readers.lean) models the [struct reader](../reader.go).
  `scan_spec` characterizes success as exactly one exported field matching
  the name under case folding. The model takes that predicate as an input.
  If the [generated selector](../../../codegen/testserver/tablemode/batchglobal/functions/generated.go#L671)
  matches an in-bounds slot and linking succeeds, `read_eq` proves that the
  linked reader returns the same value regardless of schema and struct order.
- [Arguments.lean](Arguments.lean) compares the two map strategies in
  [parseFieldArgs](../args.go#L66). For distinct argument names matching the
  keys of a fresh, unaliased map, each decoder sees only its own input.
  `parseFieldArgs` proves that reuse yields the same map or first error as
  writing to a separate map. This comparison covers the table optimization
  only. It assumes no argument directives.
- [ScalarLists.lean](ScalarLists.lean) compares [generated list decoding](../../../codegen/testserver/tablemode/functions/generated.go#L10926)
  with [listInputSetter](../input.go#L719) after null handling and list coercion.
  Given the same element decoder and path function, `decode_eq` proves that
  constructing paths only on failure preserves value order and the first
  error with its path.
- [ListOutput.lean](ListOutput.lean) models [generated list output](../../../codegen/testserver/tablemode/functions/generated.go)
  and [marshalList](../types.go#L140). Both Go loops scan for nulls.
  `scan_eq` justifies representing one scan with `List.any`.
  `output_eq` proves equal values and error paths for arbitrary finite list
  nesting, widths, nil slices and nullability flags. Both sides use the same
  leaf results and index order. The proof assumes child errors already carry
  their paths and excludes propagation through enclosing objects.

[FuzzListOutput](../../../codegen/testserver/tablemode/list_output_test.go)
checks real responses against each other and expected JSON and error paths
for [fleet and fleets](../../../codegen/testserver/tablemode/schema.graphql).
These fields exercise propagation to a nullable field and to the root.

[TestInputTypeNamesInErrors](../../../codegen/testserver/tablemode/equivalence_test.go#L913)
records a limit on full equivalence. When an input object directive returns
the wrong type, generated package aliases can differ in the error text.

## Verify locally

Run from the repository root with Lean 4.36.0 and its standard library.
Each file prints the axioms its public theorems depend on.

```sh
for file in graphql/tableimpl/proof/*.lean; do
  lean -DwarningAsError=true "$file" || exit 1
done
go test -count=1 ./graphql/tableimpl ./codegen/testserver/tablemode
go test -run '^$' -fuzz '^FuzzListOutput$' -fuzztime=10s ./codegen/testserver/tablemode
```

The Go tests exercise the implementation separately. They do not establish
that the models capture every Go execution.
