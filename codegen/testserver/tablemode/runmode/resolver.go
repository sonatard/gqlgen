//go:generate go run ../gen -config gqlgen.yml

package runmode

import (
	"reflect"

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
	cfg := Config{Resolvers: Resolver{}, Directives: directives()}
	cfg.Complexity.Human.Height = resolvers.HeightComplexity
	cfg.Complexity.Droid.Friends = resolvers.FriendsComplexity
	cfg.Complexity.Priced.LowCost = resolvers.CostComplexity(100)
	cfg.Complexity.Priced.HighCost = resolvers.CostTimesComplexity(1000)
	cfg.Complexity.Priced.Plain = resolvers.CostComplexity(10000)
	cfg.Complexity.Priced.Scaled = resolvers.CostTimesComplexity(100000)
	return NewExecutableSchema(cfg)
}

// directives copies the fields by name: runtime mode has them in another order than the
// functions mode, so that the code of several branches merges.
func directives() DirectiveRoot {
	var root DirectiveRoot
	from, to := reflect.ValueOf(functions.SharedDirectives()), reflect.ValueOf(&root).Elem()
	for i := range to.NumField() {
		to.Field(i).Set(from.FieldByName(to.Type().Field(i).Name))
	}
	return root
}
