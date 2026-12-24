// Command buildbench prints a compile-only fixture for measuring the cost
// of registering thousands of distinct model and resolver types in one call or in groups.
package main

import (
	"flag"
	"fmt"
	"slices"
	"strings"
)

const (
	objects = 1600
	inputs  = 1100
)

func main() {
	size := flag.Int("group-size", 0, "maximum registrations per helper (zero for a single call)")
	flag.Parse()
	if *size < 0 {
		panic("group size must be non-negative")
	}
	fmt.Println(`package fixture

import (
 "context"
 "github.com/99designs/gqlgen/graphql"
 "github.com/99designs/gqlgen/graphql/runtime"
)`)

	if *size > 0 {
		fmt.Println(`import "slices"`)
	}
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

	var bindings []string
	add := func(format string, args ...any) { bindings = append(bindings, fmt.Sprintf(format, args...)) }
	for i := range objects {
		add("runtime.Object[Object%d](\"Object%d\"),\n", i, i)
		add("runtime.StoredField(\"Object%d\", \"items\"),\n", i)
	}
	for i := range inputs {
		add("runtime.Input[Input%d](\"Input%d\"),\n", i, i)
	}
	for i := 0; i < objects; i += 4 {
		add("runtime.Query(\"object%d\", func(context.Context, struct{ ID string; Input *Input%d })(*Object%d, error){return nil,nil}),\n", i, i%inputs, i)
	}
	for i := 0; i < inputs; i += 4 {
		add("runtime.Mutation(\"update%d\", func(context.Context, struct{ Input Input%d })(*Object%d, error){return nil,nil}),\n", i, i, i%objects)
	}
	if *size == 0 {
		fmt.Println("func Schema(sdl string) graphql.ExecutableSchema { return runtime.MustNewExecutableSchema(sdl,")
		fmt.Print(strings.Join(bindings, ""))
		fmt.Println(") }")
		return
	}
	var calls []string
	for group := range slices.Chunk(bindings, *size) {
		name := fmt.Sprintf("group%d", len(calls))
		calls = append(calls, name+"()")
		fmt.Printf("func %s() []runtime.Binding { return []runtime.Binding{\n%s}}\n", name, strings.Join(group, ""))
	}
	fmt.Printf("func Schema(sdl string) graphql.ExecutableSchema { return runtime.MustNewExecutableSchema(sdl,slices.Concat(%s)...) }\n", strings.Join(calls, ","))
}
