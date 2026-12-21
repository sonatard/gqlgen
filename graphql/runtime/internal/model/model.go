package model

type User struct {
	ID      string
	Name    string
	Profile *Profile
}

type Profile struct {
	City string
}

type Filter struct {
	Prefix string
	Limit  int
}

type Options struct {
	Tags    []string
	Filters []*Filter
}
