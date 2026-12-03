package directive_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hollis-labs/libs/core/contracts/directive"
)

// The directives/1 definition hash. A change to the schema changes it; a
// published version never changes, so a change here needs a new version.
const wantHash = "b9491d0ed0086e3c6d50928e7654228a7a73e33dd5c7782983f67a2e2d9a183d"

func TestHash(t *testing.T) {
	if got := directive.Hash(); got != wantHash {
		t.Fatalf("directives/1 hash = %s, want %s", got, wantHash)
	}
}

func TestDefinitionsCompile(t *testing.T) {
	for _, def := range []string{directive.DefResult, directive.DefDirective, directive.DefSegment,
		directive.DefDiagnostic, directive.DefRegistry, directive.DefCommand, "position", "span", "arg"} {
		if err := directive.ValidateJSON(def, []byte(`{}`)); err == nil {
			t.Errorf("%s accepts {}", def)
		} else if strings.Contains(err.Error(), "no definition") {
			t.Error(err)
		}
	}
	if err := directive.ValidateJSON("nope", []byte(`{}`)); err == nil {
		t.Fatal("unknown definition accepted")
	}
}

func sample() directive.Result {
	conf := 0.45
	return directive.Result{
		Version: directive.Version,
		Directives: []directive.Directive{
			{
				ID: "d1", Command: "topic", Canonical: "topic", Category: directive.Structure, Prompt: "Rust lifetimes",
				Position:  directive.Position{Unit: directive.UnitTurn, TurnID: "m1", Line: 1, Col: 1},
				SegmentID: "s1", Confidence: 1, Status: directive.Accepted, Hash: strings.Repeat("a", 64),
			},
			{
				ID: "d2", Command: "n", Canonical: "note", Category: directive.Action, Prompt: "#blog worth a post",
				Args: map[string]string{"format": "post"}, Tags: []string{"#blog"}, MapsTo: "recipe.note",
				Position:  directive.Position{Unit: directive.UnitTurn, TurnID: "m3", Line: 1, Col: 3},
				SegmentID: "s1",
				Scope: &directive.Span{
					Start: directive.Position{Unit: directive.UnitTurn, TurnID: "m1", Line: 1},
					End:   directive.Position{Unit: directive.UnitTurn, TurnID: "m2", Line: 4},
				},
				Config:     map[string]string{"voice": "formal"},
				Confidence: 0.75, Status: directive.Review, Reasons: []string{"in_list_item"},
				Hash: strings.Repeat("b", 64),
			},
		},
		Segments: []directive.Segment{{
			ID: "s1", Kind: directive.Topic, Title: "Rust lifetimes",
			Span: directive.Span{
				Start: directive.Position{Unit: directive.UnitTurn, TurnID: "m1", Line: 1},
				End:   directive.Position{Unit: directive.UnitTurn, TurnID: "m3", Line: 1},
			},
			Config: map[string]string{"voice": "formal"},
		}},
		Diagnostics: []directive.Diagnostic{{
			Severity: directive.Info, Code: "dropped", Message: "not a directive",
			Position: directive.Position{Unit: directive.UnitTurn, TurnID: "m2", Line: 2, Col: 3},
			Command:  "foo", Confidence: &conf, Reasons: []string{"unknown_command", "in_list_item"},
		}},
	}
}

func TestRoundTrip(t *testing.T) {
	in := sample()
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(in)
	out, err := directive.ParseResult(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip:\n%+v\n%+v", in, out)
	}
	d, _ := json.Marshal(in.Directives[1])
	if _, err := directive.ParseDirective(d); err != nil {
		t.Fatal(err)
	}
	s, _ := json.Marshal(in.Segments[0])
	if _, err := directive.ParseSegment(s); err != nil {
		t.Fatal(err)
	}
}

func TestRejects(t *testing.T) {
	mutate := map[string]func(*directive.Result){
		"version":           func(r *directive.Result) { r.Version = "directives/2" },
		"bad hash":          func(r *directive.Result) { r.Directives[0].Hash = "xyz" },
		"confidence":        func(r *directive.Result) { r.Directives[0].Confidence = 1.5 },
		"status":            func(r *directive.Result) { r.Directives[0].Status = "dropped" },
		"turn without id":   func(r *directive.Result) { r.Directives[0].Position.TurnID = "" },
		"line with turn id": func(r *directive.Result) { r.Directives[0].Position.Unit = directive.UnitLine },
		"line zero":         func(r *directive.Result) { r.Directives[0].Position.Line = 0 },
		"command case":      func(r *directive.Result) { r.Directives[0].Command = "Topic" },
		"tag":               func(r *directive.Result) { r.Directives[1].Tags = []string{"blog"} },
		"segment kind":      func(r *directive.Result) { r.Segments[0].Kind = "chapter" },
		"arg key":           func(r *directive.Result) { r.Directives[1].Args = map[string]string{"Bad": "x"} },
		"severity":          func(r *directive.Result) { r.Diagnostics[0].Severity = "error" },
	}
	for name, m := range mutate {
		r := sample()
		m(&r)
		if err := r.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	raw, _ := json.Marshal(sample())
	extra := strings.Replace(string(raw), `"version"`, `"extra":1,"version"`, 1)
	if _, err := directive.ParseResult([]byte(extra)); err == nil {
		t.Error("unknown field accepted")
	}
	dup := strings.Replace(string(raw), `"version"`, `"version":"directives/1","version"`, 1)
	if _, err := directive.ParseResult([]byte(dup)); err == nil {
		t.Error("duplicate key accepted")
	}
}

func TestRegistry(t *testing.T) {
	ok := `{"version":1,"commands":[
		{"name":"topic","aliases":["new-topic"],"category":"structure","structure":"topic"},
		{"name":"config","category":"config","args":{"open":true}},
		{"name":"todo","category":"action","args":{"keys":[{"name":"priority","enum":["low","high"]},{"name":"due","type":"string","required":true}]},"maps_to":"recipe.todo"},
		{"name":"old","category":"action","disabled":true},
		{"name":"new","aliases":["old"],"category":"action"}]}`
	r, err := directive.ParseRegistry([]byte(ok))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{
		"version 2":         `{"version":2,"commands":[]}`,
		"structure no role": `{"version":1,"commands":[{"name":"a","category":"structure"}]}`,
		"role on action":    `{"version":1,"commands":[{"name":"a","category":"action","structure":"topic"}]}`,
		"bad arg type":      `{"version":1,"commands":[{"name":"a","category":"action","args":{"keys":[{"name":"k","type":"date"}]}}]}`,
		"duplicate alias":   `{"version":1,"commands":[{"name":"a","category":"action"},{"name":"b","aliases":["a"],"category":"action"}]}`,
		"duplicate arg":     `{"version":1,"commands":[{"name":"a","category":"action","args":{"keys":[{"name":"k"},{"name":"k"}]}}]}`,
		"unknown field":     `{"version":1,"commands":[{"name":"a","category":"action","color":"red"}]}`,
	} {
		if _, err := directive.ParseRegistry([]byte(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The parser module (core/directives) keeps its own copy of these types
// and the shared test vectors. When the repository is checked out whole,
// check that every expected result in the vectors and the default
// registry satisfy this contract.
func TestParserArtifactsConform(t *testing.T) {
	root := filepath.Join("..", "..", "directives")
	files, _ := filepath.Glob(filepath.Join(root, "testdata", "vectors", "*.json"))
	if len(files) == 0 {
		t.Skip("core/directives is not next to this module")
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Expected json.RawMessage `json:"expected"`
			Options  struct {
				Registry          json.RawMessage   `json:"registry"`
				RegistryOverrides []json.RawMessage `json:"registry_overrides"`
			} `json:"options"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if _, err := directive.ParseResult(v.Expected); err != nil {
			t.Errorf("%s: expected result: %v", filepath.Base(f), err)
		}
		for _, o := range v.Options.RegistryOverrides {
			if err := directive.ValidateJSON(directive.DefRegistry, o); err != nil {
				t.Errorf("%s: registry override: %v", filepath.Base(f), err)
			}
		}
	}
	def, err := os.ReadFile(filepath.Join(root, "default-registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := directive.ParseRegistry(def); err != nil {
		t.Fatalf("default registry: %v", err)
	}
}
