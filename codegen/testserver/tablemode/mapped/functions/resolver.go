//go:generate go run ../../../../../testdata/gqlgen.go -config gqlgen.yml

package functions

import "github.com/99designs/gqlgen/codegen/testserver/tablemode/mapped/model"

type Root struct{}

func (Root) Query() QueryResolver { return model.Query{} }
