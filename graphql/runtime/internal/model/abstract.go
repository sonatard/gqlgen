package model

import (
	"fmt"
	"io"
	"strings"

	"github.com/99designs/gqlgen/graphql"
)

type Code string

func (c Code) MarshalGQL(w io.Writer) {
	graphql.MarshalString(strings.ToUpper(string(c))).MarshalGQL(w)
}

func (c *Code) UnmarshalGQL(raw any) error {
	s, ok := raw.(string)
	if !ok || s == "" {
		return fmt.Errorf("expected a non-empty code")
	}
	*c = Code(s)
	return nil
}

type Node interface{ IsNode() }
type Result interface{ IsResult() }

type Book struct {
	ID    string
	Title string
	Code  Code
}

func (*Book) IsNode()   {}
func (*Book) IsResult() {}

type Author struct {
	ID   string
	Name string
}

func (*Author) IsNode()   {}
func (*Author) IsResult() {}
