package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/client"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/modelgroups"
)

func TestModelGroups(t *testing.T) {
	messages, _ := analyze(t, "modelgroups")
	require.Equal(
		t,
		[]string{
			"expected exported pointer field in model group: User",
			"duplicate type registration for User",
		},
		messages,
	)
	require.PanicsWithValue(t, "runtime: "+messages[0], modelgroups.BadField)
	require.PanicsWithValue(t, "runtime: duplicate object User", modelgroups.Duplicate)
	srv := handler.New(modelgroups.Valid())
	srv.AddTransport(transport.POST{})
	var result struct {
		User struct {
			Name string
			Tags []string
		}
	}
	client.New(srv).MustPost(`{user(filter:{name:"Ana"}){name tags(limit:1)}}`, &result)
	require.Equal(t, "Ana", result.User.Name)
	require.Equal(t, []string{"go"}, result.User.Tags)
}
