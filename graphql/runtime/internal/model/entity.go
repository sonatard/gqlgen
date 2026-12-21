package model

type Product struct {
	ID   string
	Name string
}

func (*Product) IsEntity() {}
