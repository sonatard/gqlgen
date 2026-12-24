---
title: Model generation
description: Examples of ways to alter generated model output
linkTitle: Model Generation
menu: { main: {parent: 'reference', weight: 10 }}
---

While we do our best to create Go models that are equivalent to their GraphQL counterparts, it can sometimes be
advantageous, or even necessary, to have control over some aspects of this output depending on runtime environment.

## json ",omitempty"

By default, fields that are marked as nullable in the GraphQL schema, e.g. `field: String` rather than `field: String!`,
have the [json ",omitempty"](https://pkg.go.dev/encoding/json#Marshal) field tag applied to them.  This is probably fine
if the downstream consumers of json serialized representations of this model are all written in Go, but obviously this
is not always true.

To that end, you expressly disable the addition of the `,omitempty` json field tag by setting the top-level
[config](https://gqlgen.com/config/) field `enable_model_json_omitempty_tag` to `false`:

### Examples

```graphql
# graphql

type OmitEmptyJsonTagTest {
    ValueNonNil: String!
    Value: String
}
```

Without `enable_model_json_omitempty_tag` configured:

```go
type OmitEmptyJSONTagTest struct {
	ValueNonNil string `json:"ValueNonNil" database:"OmitEmptyJsonTagTestValueNonNil"`

	Value *string `json:"Value,omitempty" database:"OmitEmptyJsonTagTestValue"`
}
```

With `enable_model_json_omitempty_tag: true` (same as un-configured):

```go
type OmitEmptyJSONTagTest struct {
	ValueNonNil string `json:"ValueNonNil" database:"OmitEmptyJsonTagTestValueNonNil"`

	Value *string `json:"Value,omitempty" database:"OmitEmptyJsonTagTestValue"`
}
```

## json ",omitzero"

Fields marked as nullable in the GraphQL schema, e.g. `field: String` rather than `field: String!`,
have the [json ",omitzero"](https://pkg.go.dev/encoding/json#Marshal) field tag applied to them.
To that end, you expressly enable the addition of the `,omitzero` json field tag by setting the top-level
[config](https://gqlgen.com/config/) field `enable_model_json_omitzero_tag` to `true`:

### Examples

enable_model_json_omitzero_tag default is false.

With `enable_model_json_omitzero_tag: false`:

```go
type OmitEmptyJSONTagTest struct {
	ValueNonNil string `json:"ValueNonNil" database:"OmitEmptyJsonTagTestValueNonNil"`

	Value *string `json:"Value" database:"OmitEmptyJsonTagTestValue"`
}
```

With `enable_model_json_omitzero_tag: true`:

```go
type OmitEmptyJSONTagTest struct {
	ValueNonNil string `json:"ValueNonNil" database:"OmitEmptyJsonTagTestValueNonNil"`

	Value *string `json:"Value,omitzero" database:"OmitEmptyJsonTagTestValue"`
}
```

## Models of parallel branches

When several branches change the schema in parallel, the generated models usually merge when the
schema files do:

- The types are in the order in which their schema file declares them. Those of one file are
  between a `// Begin types of` and an `// End types of` comment.
- The schema files are in the order of a hash of their names, so that new files with similar names
  are rarely next to each other.
- A blank line separates the fields and enum values without a description, so that gofmt does not
  align them again when one is added.
- The methods that mark the members of a union are next to the union, as the schema names them there.
- An `// End members of` or `// End methods of` comment follows the methods of a union or a type.
- An `is not declared here` comment is at the place of a type or field that the models leave out, such
  as a scalar, a type bound to a Go type or a field with a resolver.
- The imports are in three groups, each after a comment that is there without imports too.
- The base structs of `@goEmbedInterface` come before the other fields, in the order of the
  interfaces that the type implements.

Two changes to the same place of a schema file still conflict. So can two new schema files that get
the same place, a type that starts to implement an interface when another branch adds a type
next to it, and the first use of two different packages of one group of imports. Regenerate the
code after merging.

A custom `model_template` can do the same with `declarationsBySource`, `unionMembers`,
`ownImplementations`, `fieldLines` and `getterLines`, as the
[default template](https://github.com/99designs/gqlgen/blob/master/plugin/modelgen/models.gotpl)
does.
