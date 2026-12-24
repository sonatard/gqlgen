package model

type Hello struct {
	Name      string
	Secondary string
}

func (Hello) IsEntity() {}

type World struct {
	Foo string
	Bar int
}

func (World) IsEntity() {}

type MultiHelloMultiKey struct {
	Name string
	Key2 string
}

func (MultiHelloMultiKey) IsEntity() {}

type ExternalExtension struct {
	UPC     string
	Reviews []*World
}

func (ExternalExtension) IsEntity() {}

type NestedKey struct {
	ID    string
	Hello *Hello
}

func (NestedKey) IsEntity() {}

type MoreNesting struct {
	ID    string
	World *World
}

func (MoreNesting) IsEntity() {}

type VeryNestedKey struct {
	ID     string
	Hello  *Hello
	World  *World
	Nested *NestedKey
	More   *MoreNesting
}

func (VeryNestedKey) IsEntity() {}

type MultiHelloMultiKeyByNamesInput struct {
	Name string `json:"name"`
}

type MultiHelloMultiKeyByKey2sInput struct {
	Key2 string `json:"key2"`
}
