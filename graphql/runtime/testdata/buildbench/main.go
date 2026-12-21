// Command buildbench prints a compile-only fixture for measuring the cost
// of registering thousands of distinct model and resolver types in one call.
package main

import "fmt"

const (
	objects = 1600
	inputs  = 1100
)

func main() {
	fmt.Println(`package fixture

import (
 "context"
 "github.com/99designs/gqlgen/graphql"
 "github.com/99designs/gqlgen/graphql/runtime"
)`)

	for i := range objects {
		fmt.Printf("type Object%d struct { ID, Name string; Count *int; Next *Object%d; Items []*Object%d }\n", i, (i+1)%objects, (i+2)%objects)
	}
	for i := range inputs {
		fmt.Printf("type Input%d struct { ID string; Name *string; Count *int; Kinds []string; Flag *bool", i)
		if i%4 == 0 && i+1 < inputs {
			fmt.Printf("; Child *Input%d", i+1)
		}
		fmt.Println(" }")
	}

	fmt.Println("func Schema(sdl string) graphql.ExecutableSchema { return runtime.MustNewExecutableSchema(sdl,")
	for i := range objects {
		fmt.Printf("runtime.Object[Object%d](\"Object%d\"), runtime.StoredField(\"Object%d\", \"items\"),\n", i, i, i)
	}
	for i := range inputs {
		fmt.Printf("runtime.Input[Input%d](\"Input%d\"),\n", i, i)
	}
	for i := 0; i < objects; i += 4 {
		fmt.Printf("runtime.Query(\"object%d\", func(context.Context, struct{ ID string; Input *Input%d })(*Object%d, error){return nil,nil}),\n", i, i%inputs, i)
	}
	for i := 0; i < inputs; i += 4 {
		fmt.Printf("runtime.Mutation(\"update%d\", func(context.Context, struct{ Input Input%d })(*Object%d, error){return nil,nil}),\n", i, i, i%objects)
	}
	fmt.Println(") }")
}
