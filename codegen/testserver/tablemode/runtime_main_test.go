package tablemode_test

import (
	"bytes"
	"context"
	_ "embed"
	"slices"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/formatter"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/99designs/gqlgen/codegen/testserver/tablemode/models"
	"github.com/99designs/gqlgen/codegen/testserver/tablemode/resolvers"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/runtime"
)

//go:embed schema.graphql
var mainSDL string

// Keep the original field definitions and defaults. Runtime requires a resolver
// for every root field, so expose only the roots with typed bindings so far.
func mainRuntime() graphql.ExecutableSchema {
	doc, err := parser.ParseSchema(&ast.Source{Input: mainSDL})
	if err != nil {
		panic(err)
	}
	for _, def := range doc.Definitions {
		switch def.Name {
		case "OmittableInput":
			// The shared Go model already encodes @goField(omittable: true).
			for _, field := range def.Fields {
				field.Directives = slices.DeleteFunc(field.Directives, func(d *ast.Directive) bool { return d.Name == "goField" })
			}
		case "Query", "Subscription":
			def.Fields = slices.DeleteFunc(def.Fields, func(f *ast.FieldDefinition) bool {
				switch f.Name {
				case "echoOmittable", "echoNullified", "money", "roles", "withDefaults", "trimmed", "stubbed", "failingStream", "panickingStream":
					return false
				}
				return true
			})
		}
	}
	doc.Definitions = slices.DeleteFunc(doc.Definitions, func(d *ast.Definition) bool { return d.Name == "Mutation" })
	var buf bytes.Buffer
	formatter.NewFormatter(&buf).FormatSchemaDocument(doc)
	q, s := resolvers.Query{}, resolvers.Subscription{}
	return runtime.MustNewExecutableSchema(buf.String(),
		runtime.Enum[models.Role]("Role"), runtime.Enum[models.Episode]("Episode"),
		runtime.Scalar[models.Money]("Money"), runtime.Input[models.NestedInput]("NestedInput"),
		runtime.Directive("nullify", simpleDirective(resolvers.Nullify)),
		runtime.Directive("trimArg", simpleDirective(resolvers.TrimArg)),
		runtime.Directive("upper", simpleDirective(resolvers.Upper)),
		runtime.Input[models.OmittableInput]("OmittableInput"),
		runtime.Query("echoOmittable", func(ctx context.Context, a struct{ Input models.OmittableInput }) (string, error) {
			return q.EchoOmittable(ctx, a.Input)
		}),
		runtime.Query("echoNullified", func(ctx context.Context, a struct{ Value *string }) (string, error) {
			return q.EchoNullified(ctx, a.Value)
		}),
		runtime.Query("money", func(ctx context.Context, a struct{ Amount models.Money }) (models.Money, error) {
			return q.Money(ctx, a.Amount)
		}),
		runtime.Query("roles", withoutArgs(q.Roles)),
		runtime.Query("withDefaults", func(ctx context.Context, a struct {
			A *int
			B *string
			C []models.Episode
			D *models.NestedInput
		}) (string, error) {
			return q.WithDefaults(ctx, a.A, a.B, a.C, a.D)
		}),
		runtime.Query("trimmed", func(ctx context.Context, a struct{ Text string }) (string, error) { return q.Trimmed(ctx, a.Text) }),
		runtime.Query("stubbed", withoutArgs(q.Stubbed)),
		runtime.Subscription("failingStream", withoutArgs(s.FailingStream)),
		runtime.Subscription("panickingStream", withoutArgs(s.PanickingStream)),
	)
}

func withoutArgs[T any](fn func(context.Context) (T, error)) func(context.Context, struct{}) (T, error) {
	return func(ctx context.Context, _ struct{}) (T, error) { return fn(ctx) }
}

func simpleDirective(fn func(context.Context, any, graphql.Resolver) (any, error)) func(context.Context, any, graphql.Resolver, struct{}) (any, error) {
	return func(ctx context.Context, obj any, next graphql.Resolver, _ struct{}) (any, error) {
		return fn(ctx, obj, next)
	}
}
