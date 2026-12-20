# Equivalence of selected table operations

The correspondence between each Lean model and the Go code requires manual
review. These proofs do not verify the Go scheduler, arbitrary callbacks or
complete GraphQL responses.

## What the proofs establish

- [Delivery.lean](Delivery.lean) compares upfront and [lazy deferred group
  creation](../object.go#L564). Given the same registration and emission
  functions, complete schedules yield the same patches up to permutation.
  The countdown covers active incremental responses with no new jobs.
  The [stream model](../subscription.go#L183) compares finite traces with
  [functions mode](../../resolve_field.go#L89) given identical receive
  decisions and event marshaling. It distinguishes a null event from end
  of stream. It does not decide races between cancellation and a ready send.
- [Batch.lean](Batch.lean) models the [shared batch cache](../../batch.go#L115).
  Given deterministic results per group and alias and linearized cache
  operations, each initially absent requested alias causes one resolver
  call. For valid result vectors, `remap_eq` preserves the original error
  index when the group index map inverts the parent positions.
- [FieldOrder.lean](FieldOrder.lean) models compatible field selections after
  fragment expansion. `selected` and `once` characterize inclusion and
  uniqueness under skip and include flags. Both modes share
  [CollectFields](../../executable_schema.go#L42).
  Given matching per-slot results and complete schedules, `slot_result`
  and `query_eq` show that [indexed writes](../../fieldset.go#L198)
  preserve response order regardless of completion order. This assumes a
  valid object with distinct collected aliases and no deferred fields.
  `linked_query_eq` compares a name switch with the
  [field index](../object.go#L340) for any permutation of the same unique
  name-to-handler pairs. It assumes known field names and shared invocation
  semantics, allowing different arguments per alias. It does not verify how
  the generator constructs the handlers.
  `mutation_eq` allows state changes and proves equal outputs and final
  state for serial traversal given equal transitions on selected fields.
  [Field order tests](../../../codegen/testserver/tablemode/field_order_test.go)
  compare exact JSON, force reverse middleware completion and check serial
  mutation traces. The fuzzer also checks merged child selection order.
- [Directives.lean](Directives.lean) compares [generated closure nesting](../../../codegen/field.gotpl#L47)
  with [chain and run](../directive.go#L115). For identical wrappers in
  declaration order, `chain_eq` and `run_eq` show equal composition even
  when a wrapper skips or repeats its continuation. `resolve_eq` adds the
  object, field, query and executor layers. This assumes the same argument
  decoding and callback semantics. [Directive tests](../../../codegen/testserver/tablemode/directive_order_test.go)
  check context forwarding, entry and exit order, early return, repeated
  calls and errors on an aliased field.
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
  and object nesting, list widths, nil slices and nullability flags.
  [Object invalidation](../object.go#L620) distinguishes ordinary nulls in
  required fields from runtime-required nulls in nullable fields.
  `invalid_eq` relates the invalid field count to a scan of completed fields.
  `collapse_iff` characterizes exactly when a parent becomes null.
  Both modes share leaf results, collected field order and path construction.
  Paths use field positions in place of response keys. The model assumes
  completed field jobs, no counter overflow and no deferred responses.

[Delivery tests](../../../codegen/testserver/tablemode/delivery_test.go)
compare event sequences, deferred payloads and batch error paths against
expected results in both modes. [Stream tests](../subscription_test.go)
check event context fallback, cancellation and closure in the table runtime.

[TestObjectNullBubbling](../../../codegen/testserver/tablemode/null_bubbling_test.go)
checks every nullable and required edge combination through depth five.
It checks aliased error paths and sibling values against expected responses.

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
go test -race -count=1 ./graphql ./graphql/tableimpl ./codegen/testserver/tablemode
go test -run '^$' -fuzz '^FuzzFieldSelection$' -fuzztime=10s ./codegen/testserver/tablemode
go test -run '^$' -fuzz '^FuzzListOutput$' -fuzztime=10s ./codegen/testserver/tablemode
```

The Go tests exercise the implementation separately. They do not establish
that the models capture every Go execution.
