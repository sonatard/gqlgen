// Package model declares structs whose Go names differ from the GraphQL
// names, as when a schema binds existing application types.
package model

// Account keeps an untagged Kind next to the field tagged as kind.
type Account struct {
	ID        string
	CreatedAt string
	Title     string
	OwnerName *string
	Kind      int
	Category  string   `gqlgen:"kind"`
	Labels    []string `gqlgen:"tags,omitempty"`
}

// AccountFilter uses the same mappings for input.
type AccountFilter struct {
	AccountID string
	Title     string
	OwnerName *string
	Kind      int
	Category  string   `gqlgen:"kind"`
	Labels    []string `gqlgen:"tags,omitempty"`
}
