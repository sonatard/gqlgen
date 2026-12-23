//go:generate go run ../gen -config gqlgen.yml

package runmode

import (
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/functions"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/resolvers"
	"github.com/99designs/gqlgen/graphql"
)

type Resolver struct{}

func (Resolver) Query() QueryResolver                 { return resolvers.Query{} }
func (Resolver) Mutation() MutationResolver           { return resolvers.Mutation{} }
func (Resolver) Human() HumanResolver                 { return resolvers.Human{} }
func (Resolver) Droid() DroidResolver                 { return resolvers.Droid{} }
func (Resolver) Starship() StarshipResolver           { return resolvers.Starship{} }
func (Resolver) ResolvedInput() ResolvedInputResolver { return resolvers.ResolvedInput{} }
func (Resolver) Subscription() SubscriptionResolver   { return resolvers.Subscription{} }

func NewSchema() graphql.ExecutableSchema {
	cfg := Config{Resolvers: Resolver{}, Directives: DirectiveRoot(functions.SharedDirectives())}
	cfg.Complexity.Human.Height = resolvers.HeightComplexity
	cfg.Complexity.Droid.Friends = resolvers.FriendsComplexity
	return NewExecutableSchema(cfg)
}
