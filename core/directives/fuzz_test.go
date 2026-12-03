package directives

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func seeds(f *testing.F) {
	files, _ := filepath.Glob(filepath.Join("testdata", "vectors", "*.json"))
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			f.Fatal(err)
		}
		var v struct {
			Input Input `json:"input"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			f.Fatal(err)
		}
		if v.Input.Turns == nil {
			f.Add(v.Input.Text)
			continue
		}
		var parts []string
		for _, t := range v.Input.Turns {
			parts = append(parts, t.Text)
		}
		f.Add(strings.Join(parts, "\x00"))
	}
	f.Add("::zoom\n::zoom_out\n::zoom_out\n::context_end\n::topic\n")
	f.Add("::todo due=\"x\\\" priority=high\n| ::note | x\n- ::config a=b\n")
}

// FuzzParse checks that Parse never panics and that its result holds the
// contract's invariants, for plain text and (split on NUL) for turns.
func FuzzParse(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, s string) {
		check(t, Parse(Text(s), Options{}), nil)
		var turns []Turn
		order := map[string]int{}
		for i, part := range strings.Split(s, "\x00") {
			id := ""
			if i%2 == 0 {
				id = "t" + strconv.Itoa(i)
			}
			turns = append(turns, Turn{ID: id, Role: "user", Text: part})
			if id == "" {
				id = "#" + strconv.Itoa(i+1)
			}
			order[id] = i
		}
		check(t, Parse(Turns(turns...), Options{AllowListItems: true, Accept: 0.6, Review: 0.3}), order)
	})
}

// check verifies the invariants of r. order maps turn IDs to their index
// (nil for a text input).
func check(t *testing.T, r Result, order map[string]int) {
	t.Helper()
	before := func(a, b Position) bool {
		if order[a.TurnID] != order[b.TurnID] {
			return order[a.TurnID] < order[b.TurnID]
		}
		return a.Line < b.Line
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	if r.Version != Version || r.Directives == nil || r.Segments == nil || r.Diagnostics == nil {
		t.Fatalf("bad result envelope: %+v", r)
	}
	segs := map[string]Segment{}
	for i, s := range r.Segments {
		if s.ID != "s"+strconv.Itoa(i+1) {
			t.Fatalf("segment id %s at %d", s.ID, i)
		}
		if s.ParentID != "" {
			if _, ok := segs[s.ParentID]; !ok {
				t.Fatalf("segment %s: parent %s not before it", s.ID, s.ParentID)
			}
		}
		if before(s.Span.End, s.Span.Start) {
			t.Fatalf("segment %s: span ends before it starts: %+v", s.ID, s.Span)
		}
		segs[s.ID] = s
	}
	for i, d := range r.Directives {
		if d.ID != "d"+strconv.Itoa(i+1) {
			t.Fatalf("directive id %s at %d", d.ID, i)
		}
		if d.Confidence < 0 || d.Confidence > 1 || (d.Status != Accepted && d.Status != Review) {
			t.Fatalf("%s: confidence %v status %q", d.ID, d.Confidence, d.Status)
		}
		if len(d.Hash) != 64 || d.Position.Line < 1 || d.Position.Col < 1 {
			t.Fatalf("%s: hash %q position %+v", d.ID, d.Hash, d.Position)
		}
		if d.SegmentID != "" {
			if _, ok := segs[d.SegmentID]; !ok {
				t.Fatalf("%s: unknown segment %s", d.ID, d.SegmentID)
			}
		}
		if d.Scope != nil {
			if before(d.Scope.End, d.Scope.Start) || !before(d.Scope.End, d.Position) {
				t.Fatalf("%s: scope %+v at %+v", d.ID, d.Scope, d.Position)
			}
		}
	}
}

// FuzzParseRegistryYAML checks that the YAML reader never panics.
func FuzzParseRegistryYAML(f *testing.F) {
	f.Add(yamlRegistry)
	f.Add("version: 1\ncommands:\n- name: a\n  category: action\n")
	f.Add("a: [\"x\", 'y''z', 1, true, ~]\nb:\n  - - c\n")
	f.Fuzz(func(t *testing.T, s string) {
		_, _ = ParseRegistryYAML([]byte(s))
	})
}
