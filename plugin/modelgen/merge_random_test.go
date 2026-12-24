//go:build !race

package modelgen

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/codegen/config"
)

// randomType is a type of a randomSchema.
type randomType struct {
	kind, name, desc string
	implements       string
	members          []randomMember
}

// randomMember is a field, an enum value or a member of a union.
type randomMember struct{ name, typ, desc string }

// randomSchema holds the types of each schema file.
type randomSchema map[string][]*randomType

func (s randomSchema) clone() randomSchema {
	res := randomSchema{}
	for file, types := range s {
		for _, typ := range types {
			c := *typ
			c.members = slices.Clone(typ.members)
			res[file] = append(res[file], &c)
		}
	}
	return res
}

func (s randomSchema) render() map[string]string {
	res := map[string]string{"query.graphql": "type Query {\n  ok: Boolean\n}\n"}
	for file, types := range s {
		var sb strings.Builder
		// The descriptions have one line: Git matches lines with only the quotes of different
		// descriptions, and so merges some schemas that change the same place.
		describe := func(indent, desc string) {
			if desc != "" {
				fmt.Fprintf(&sb, "%s\"\"\"%s\"\"\"\n", indent, desc)
			}
		}
		for _, typ := range types {
			describe("", typ.desc)
			if typ.kind == "union" {
				fmt.Fprintf(&sb, "union %s =\n", typ.name)
				for _, m := range typ.members {
					fmt.Fprintf(&sb, "  | %s\n", m.name)
				}
				sb.WriteString("\n")
				continue
			}
			fmt.Fprintf(&sb, "%s %s%s {\n", typ.kind, typ.name, typ.implements)
			for _, m := range typ.members {
				describe("  ", m.desc)
				sb.WriteString("  " + m.name)
				if m.typ != "" {
					sb.WriteString(": " + m.typ)
				}
				sb.WriteString("\n")
			}
			sb.WriteString("}\n\n")
		}
		res[file] = sb.String()
	}
	return res
}

// randomEditor makes the changes of one branch.
type randomEditor struct {
	*rand.Rand
	prefix string // of the names it adds, so that no two branches add the same name
	count  int
}

func (e *randomEditor) name() string {
	e.count++
	return fmt.Sprintf("%s%d%s", e.prefix, e.count, strings.Repeat("Long", e.IntN(4)))
}

func (e *randomEditor) desc() string {
	if e.IntN(2) == 0 {
		return ""
	}
	return "Describes " + e.name()
}

func (e *randomEditor) member(kind string) randomMember {
	if kind == "enum" {
		return randomMember{name: "V_" + e.name(), desc: e.desc()}
	}
	types := []string{"String", "Int!", "[Float!]!", "Boolean", "ID!", "[String]"}
	return randomMember{name: "f" + e.name(), typ: types[e.IntN(len(types))], desc: e.desc()}
}

func (e *randomEditor) newType() *randomType {
	kinds := []string{"type", "type", "input", "enum", "interface"}
	typ := &randomType{kind: kinds[e.IntN(len(kinds))], name: "T" + e.name(), desc: e.desc()}
	for range 1 + e.IntN(4) {
		typ.members = append(typ.members, e.member(typ.kind))
	}
	return typ
}

// edit makes one random change to s and returns what it did.
func (e *randomEditor) edit(s randomSchema) string {
	files := slices.Sorted(maps.Keys(s))
	file := files[e.IntN(len(files))]
	types := s[file]
	op := e.IntN(20)
	switch {
	case op == 0:
		file = "new_" + e.name() + ".graphql"
		s[file] = []*randomType{e.newType(), e.newType()}
		return "add " + file
	case op <= 4 || len(types) == 0:
		typ := e.newType()
		s[file] = slices.Insert(types, e.IntN(len(types)+1), typ)
		return "add " + typ.name + " to " + file
	}
	typ := types[e.IntN(len(types))]
	if typ.kind == "union" {
		var objects []string
		for _, file := range files {
			for _, t := range s[file] {
				in := slices.ContainsFunc(typ.members, func(m randomMember) bool {
					return m.name == t.name
				})
				// Two branches must not add one type to a union, at two places of it.
				mine := (len(t.name)+int(t.name[len(t.name)-1])+int(e.prefix[0]))%3 == 0
				if t.kind == "type" && !in && mine {
					objects = append(objects, t.name)
				}
			}
		}
		if len(objects) == 0 {
			return "nothing"
		}
		m := randomMember{name: objects[e.IntN(len(objects))]}
		typ.members = slices.Insert(typ.members, e.IntN(len(typ.members)+1), m)
		return "add " + m.name + " to union " + typ.name
	}
	i := e.IntN(len(typ.members))
	m := &typ.members[i]
	implemented := typ.implements != "" || typ.name == "Node"
	switch {
	case op <= 13:
		added := e.member(typ.kind)
		insert := func(t *randomType) {
			t.members = slices.Insert(t.members, e.IntN(len(t.members)+1), added)
		}
		insert(typ)
		if typ.name == "Node" {
			for _, file := range files {
				for _, t := range s[file] {
					if t.implements != "" {
						insert(t)
					}
				}
			}
		}
		return "add " + typ.name + "." + added.name
	case op <= 15 && len(typ.members) > 1 && !implemented:
		name := m.name
		typ.members = slices.Delete(typ.members, i, i+1)
		return "remove " + typ.name + "." + name
	case op <= 17 && typ.kind != "enum" && !implemented:
		m.typ = "[[" + e.member("type").typ + "]]"
		return "change the type of " + typ.name + "." + m.name
	case op == 18:
		typ.desc = e.desc()
		return "describe " + typ.name
	default:
		m.desc = e.desc()
		return "describe " + typ.name + "." + m.name
	}
}

// randomBase returns the schema that the branches change.
func randomBase(e *randomEditor) randomSchema {
	s := randomSchema{}
	node := &randomType{
		kind: "interface", name: "Node", desc: e.desc(),
		members: []randomMember{{name: "id", typ: "ID!"}, {name: "tags", typ: "[String!]"}},
	}
	var objects []string
	for _, file := range []string{"a.graphql", "b.graphql", "sub/c.graphql"} {
		for range 2 + e.IntN(4) {
			typ := e.newType()
			if typ.kind == "type" {
				objects = append(objects, typ.name)
				if e.IntN(2) == 0 {
					typ.implements = " implements Node"
					typ.members = append(slices.Clone(node.members), typ.members...)
				}
			}
			s[file] = append(s[file], typ)
		}
	}
	s["a.graphql"] = append(s["a.graphql"], node)
	plain := &randomType{kind: "type", name: "Plain", members: []randomMember{e.member("type")}}
	s["b.graphql"] = append(s["b.graphql"], plain)
	for _, name := range []string{"UnionA", "UnionB"} {
		union := &randomType{kind: "union", name: name, members: []randomMember{{name: "Plain"}}}
		for _, object := range objects {
			if e.IntN(2) == 0 {
				union.members = append(union.members, randomMember{name: object})
			}
		}
		s["b.graphql"] = append(s["b.graphql"], union)
	}
	return s
}

// randomConfigs are the options that change what the template generates.
var randomConfigs = map[string]func(*config.Config){
	"default":              func(*config.Config) {},
	"omit getters":         func(c *config.Config) { c.OmitGetters = true },
	"omit checks":          func(c *config.Config) { c.OmitInterfaceChecks = true },
	"omit JSON marshalers": func(c *config.Config) { c.OmitEnumJSONMarshalers = true },
	"omit root models":     func(c *config.Config) { c.OmitRootModels = true },
	"omittable":            func(c *config.Config) { c.NullableInputOmittable = true },
	"struct values":        func(c *config.Config) { c.StructFieldsAlwaysPointers = false },
}

// TestMergeRandomBranches merges, one after the other, the models of three branches that each
// make some random changes to a random schema. When their schemas merge, the models must merge
// too, into those that the merged schema generates.
//
// It leaves out two known conflicts: two new files that their hashes put at the same place, and
// a type that starts to implement an interface, next to a type that another branch adds.
func TestMergeRandomBranches(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	const branches = 3
	for _, name := range slices.Sorted(maps.Keys(randomConfigs)) {
		t.Run(name, func(t *testing.T) {
			seeds := 3
			if name == "default" {
				seeds = 30
			}
			generate := modelsGenerator(t, randomConfigs[name])
			dir := t.TempDir()
			merge := func(a, base, b string) (string, bool) {
				var paths []string
				for i, content := range []string{a, base, b} {
					paths = append(paths, filepath.Join(dir, strconv.Itoa(i)))
					require.NoError(t, os.WriteFile(paths[i], []byte(content), 0o600))
				}
				merged, clean, err := mergeFiles(paths[0], paths[1], paths[2])
				require.NoError(t, err)
				return merged, clean
			}
			merges := 0
			for seed := range uint64(seeds) { //nolint:gosec // seeds is a small positive constant
				editor := func(branch uint64, prefix string) *randomEditor {
					return &randomEditor{Rand: rand.New(rand.NewPCG(seed, branch)), prefix: prefix}
				}
				base := randomBase(editor(0, "Base"))
				baseFiles := base.render()
				baseModels := generate(baseFiles)

				merged, models := baseFiles, baseModels
				var log []string
				newFile := false
				for branch := range uint64(branches) {
					e := editor(branch+1, string(rune('X'+branch)))
					schema := base.clone()
					var edits []string
					for range 1 + e.IntN(5) {
						edits = append(edits, e.edit(schema))
					}
					files := schema.render()
					if len(files) > len(baseFiles) {
						if newFile {
							continue
						}
						newFile = true
					}
					next, ok := mergeSchemaFiles(merged, baseFiles, files, merge)
					if !ok {
						continue
					}
					log = append(log, fmt.Sprintf("branch %d: %q", branch, edits))
					var clean bool
					models, clean = merge(models, baseModels, generate(files))
					require.True(t, clean, "seed %d: the models conflict\n%s\n%s",
						seed, strings.Join(log, "\n"), models)
					merged = next
					merges++
				}
				require.Equal(t, generate(merged), models,
					"seed %d\n%s", seed, strings.Join(log, "\n"))
			}
			require.Greater(t, merges, seeds*branches/2, "most of the branches merge")
		})
	}
}

// mergeSchemaFiles merges the files of two branches. ok is false if they conflict.
func mergeSchemaFiles(
	a, base, b map[string]string,
	merge func(a, base, b string) (string, bool),
) (merged map[string]string, ok bool) {
	merged = maps.Clone(a)
	for file, content := range b {
		switch base[file] {
		case content: // b does not change it
		case merged[file]:
			merged[file] = content
		default:
			if merged[file], ok = merge(merged[file], base[file], content); !ok {
				return nil, false
			}
		}
	}
	return merged, true
}
