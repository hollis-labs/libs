package directives

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestDefaultRegistry(t *testing.T) {
	r := DefaultRegistry()
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	want := []string{"topic", "context_start", "context_end", "zoom", "zoom_out", "config", "retry",
		"note", "todo", "idea", "follow-up", "question", "draft", "wiki", "remind", "extract", "adr"}
	var got []string
	for _, c := range r.Commands {
		got = append(got, c.Name)
		if c.Description == "" {
			t.Errorf("%s has no description", c.Name)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("commands %v", got)
	}
	ix, problems := newIndex(r)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	if ix.byName["new-topic"].Name != "topic" {
		t.Fatal("new-topic is not an alias of topic")
	}
	// A fresh copy each time.
	r.Commands[0].Name = "changed"
	if DefaultRegistry().Commands[0].Name != "topic" {
		t.Fatal("DefaultRegistry shares state")
	}
}

func TestRegistryValidate(t *testing.T) {
	bad := map[string]Registry{
		"version":        {Version: 2},
		"name":           {Version: 1, Commands: []Command{{Name: "Bad", Category: Action}}},
		"alias":          {Version: 1, Commands: []Command{{Name: "a", Aliases: []string{"B"}, Category: Action}}},
		"category":       {Version: 1, Commands: []Command{{Name: "a", Category: "other"}}},
		"no role":        {Version: 1, Commands: []Command{{Name: "a", Category: Structure}}},
		"role on action": {Version: 1, Commands: []Command{{Name: "a", Category: Action, Structure: RoleTopic}}},
		"arg type":       {Version: 1, Commands: []Command{{Name: "a", Category: Action, Args: &ArgSchema{Keys: []Arg{{Name: "k", Type: "date"}}}}}},
		"arg twice":      {Version: 1, Commands: []Command{{Name: "a", Category: Action, Args: &ArgSchema{Keys: []Arg{{Name: "k"}, {Name: "k"}}}}}},
		"arg name":       {Version: 1, Commands: []Command{{Name: "a", Category: Action, Args: &ArgSchema{Keys: []Arg{{Name: "K"}}}}}},
		"duplicate":      {Version: 1, Commands: []Command{{Name: "a", Category: Action}, {Name: "b", Aliases: []string{"a"}, Category: Action}}},
		"long name":      {Version: 1, Commands: []Command{{Name: strings.Repeat("a", 65), Category: Action}}},
	}
	for name, r := range bad {
		if err := r.Validate(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// A disabled command frees its names.
	ok := Registry{Version: 1, Commands: []Command{{Name: "a", Category: Action, Disabled: true}, {Name: "b", Aliases: []string{"a"}, Category: Action}}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestMerge(t *testing.T) {
	m := Merge(DefaultRegistry(),
		Registry{Version: 1, Commands: []Command{{Name: "note", Category: Action, MapsTo: "x"}, {Name: "standup", Category: Action}}},
		Registry{Version: 1, Commands: []Command{{Name: "standup", Category: Action, MapsTo: "y"}}},
	)
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	ix, _ := newIndex(m)
	if ix.byName["note"].MapsTo != "x" || ix.byName["n"] != nil {
		t.Fatal("note was not replaced whole")
	}
	if ix.byName["standup"].MapsTo != "y" {
		t.Fatal("later override did not win")
	}
	if len(DefaultRegistry().Commands) == len(m.Commands) {
		t.Fatal("standup not appended")
	}
}

func TestParseRegistryJSONStrict(t *testing.T) {
	if _, err := ParseRegistryJSON([]byte(`{"version":1,"commands":[],"extra":1}`)); err == nil {
		t.Fatal("unknown field accepted")
	}
	if _, err := ParseRegistryJSON([]byte(`{"version":1,"commands":[]} {}`)); err == nil {
		t.Fatal("trailing data accepted")
	}
	if _, err := ParseRegistryJSON([]byte(`{"version":1,"commands":[{"name":"x","category":"action","args":{"keys":[{"name":"k","bogus":true}]}}]}`)); err == nil {
		t.Fatal("unknown nested field accepted")
	}
}

const yamlRegistry = `
# A registry in YAML.
version: 1
commands:
  - name: standup
    aliases: [su, "stand-up"]
    category: action
    description: 'Daily standup entry: what''s done, what''s next.'
    maps_to: recipe.standup   # opaque to the parser
    args:
      keys:
        - name: team
          required: true
        - name: mood
          enum:
            - good
            - bad
        - name: points
          type: int
  - name: chapter
    category: structure
    structure: topic
  - name: idea
    category: action
    disabled: true
`

func TestParseRegistryYAML(t *testing.T) {
	r, err := ParseRegistryYAML([]byte(yamlRegistry))
	if err != nil {
		t.Fatal(err)
	}
	want := Registry{Version: 1, Commands: []Command{
		{
			Name: "standup", Aliases: []string{"su", "stand-up"}, Category: Action,
			Description: "Daily standup entry: what's done, what's next.", MapsTo: "recipe.standup",
			Args: &ArgSchema{Keys: []Arg{{Name: "team", Required: true}, {Name: "mood", Enum: []string{"good", "bad"}}, {Name: "points", Type: ArgInt}}},
		},
		{Name: "chapter", Category: Structure, Structure: RoleTopic},
		{Name: "idea", Category: Action, Disabled: true},
	}}
	if !reflect.DeepEqual(r, want) {
		a, _ := json.Marshal(r)
		b, _ := json.Marshal(want)
		t.Fatalf("got  %s\nwant %s", a, b)
	}

	// The default registry reads the same from YAML as from JSON.
	def := DefaultRegistry()
	if back, err := ParseRegistryYAML([]byte(toYAML(t, def))); err != nil || !reflect.DeepEqual(back, def) {
		t.Fatalf("default registry via YAML: %v", err)
	}
}

func TestParseRegistryYAMLRejects(t *testing.T) {
	for name, src := range map[string]string{
		"anchor":       "version: 1\ncommands: &c []\n",
		"block scalar": "version: 1\ncommands:\n  - name: a\n    category: action\n    description: |\n      text\n",
		"tab":          "version: 1\ncommands:\n\t- name: a\n",
		"bad indent":   "version: 1\n  commands: []\n",
		"duplicate":    "version: 1\nversion: 1\ncommands: []\n",
		"two docs":     "version: 1\n---\ncommands: []\n",
		"empty":        "# nothing\n",
		"flow map":     "version: 1\ncommands: [{name: a}]\n",
		"unknown key":  "version: 1\ncommands: []\nextra: 1\n",
		"inline map":   "version: 1\ncommands:\n  - name: a: b\n",
		"multi plain":  "version: 1\ncommands:\n  - name: a\n    description: one\n      two\n",
		"bad quote":    "version: 1\ncommands:\n  - name: \"a\n",
	} {
		if _, err := ParseRegistryYAML([]byte(src)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// toYAML writes a registry as YAML, quoting every string.
func toYAML(t *testing.T, r Registry) string {
	t.Helper()
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	var b strings.Builder
	b.WriteString("version: 1\ncommands:\n")
	for _, c := range r.Commands {
		b.WriteString("  - name: " + q(c.Name) + "\n")
		if len(c.Aliases) > 0 {
			var as []string
			for _, a := range c.Aliases {
				as = append(as, q(a))
			}
			b.WriteString("    aliases: [" + strings.Join(as, ", ") + "]\n")
		}
		b.WriteString("    category: " + string(c.Category) + "\n")
		if c.Structure != "" {
			b.WriteString("    structure: " + string(c.Structure) + "\n")
		}
		if c.Description != "" {
			b.WriteString("    description: " + q(c.Description) + "\n")
		}
		if c.Args != nil {
			b.WriteString("    args:\n")
			if c.Args.Open {
				b.WriteString("      open: true\n")
			}
			if len(c.Args.Keys) > 0 {
				b.WriteString("      keys:\n")
				for _, a := range c.Args.Keys {
					b.WriteString("        - name: " + q(a.Name) + "\n")
					if a.Description != "" {
						b.WriteString("          description: " + q(a.Description) + "\n")
					}
					if len(a.Enum) > 0 {
						b.WriteString("          enum:\n")
						for _, e := range a.Enum {
							b.WriteString("          - " + q(e) + "\n")
						}
					}
				}
			}
		}
	}
	return b.String()
}
