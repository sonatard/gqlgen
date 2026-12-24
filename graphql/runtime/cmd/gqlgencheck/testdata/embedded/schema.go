package embedded

import _ "embed"

//go:embed "schemas/user schema.graphqls"
var sdl string

//go:embed "schemas/user schema.graphqls"
var changed string
