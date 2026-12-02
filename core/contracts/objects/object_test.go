package objects

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type note struct {
	Title  string      `json:"title"`
	Body   string      `json:"body,omitempty"`
	Source *noteSource `json:"source,omitempty"`
}

type noteSource struct {
	URL string `json:"url,omitempty"`
}

var testTime = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func newNoteObject(t *testing.T, k *Kind[note], v note) Object {
	t.Helper()
	o := Object{
		ID:          NewID(),
		Namespace:   "project/shared/notes",
		Correlation: Correlation{Project: "shared"},
		Meta:        Meta{CreatedAt: testTime, UpdatedAt: testTime, CreatedBy: "user:a", Writer: "user:a", Revision: 1},
	}
	o, err := k.Encode(o, v)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestValidateNamespace(t *testing.T) {
	for _, ns := range []string{
		"project/p1", "project/01JZ0000000000000000000000/notes/x", "user/u1/inbox", "app/notes",
		"org/acme/shared", "session/s-1", "system", "system/kinds", "user/a@b.example/x",
	} {
		if err := ValidateNamespace(ns); err != nil {
			t.Errorf("%q: %v", ns, err)
		}
	}
	for _, ns := range []string{
		"", "project", "team/x", "Project/x", "project//x", "project/x/", "/project/x",
		"project/../x", "project/.x", "user/a b", strings.Repeat("a/", 300),
	} {
		if err := ValidateNamespace(ns); err == nil {
			t.Errorf("%q: expected an error", ns)
		}
	}
}

func TestObjectRoundTrip(t *testing.T) {
	k := MustKind[note](noteDef())
	o := newNoteObject(t, k, note{Title: "hello", Source: &noteSource{URL: "https://example.com"}})
	o.Tags = []string{NewID()}
	tomb := testTime.Add(time.Hour)
	o.Meta.TombstonedAt = &tomb
	o.Meta.UpdatedAt = tomb

	raw, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := k.Decode(parsed)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "hello" || got.Source.URL != "https://example.com" {
		t.Fatalf("decoded %+v", got)
	}
	again, _ := json.Marshal(parsed)
	if string(again) != string(raw) {
		t.Fatalf("round trip changed the envelope:\n%s\n%s", raw, again)
	}
}

func TestObjectEnvelopeStrict(t *testing.T) {
	k := MustKind[note](noteDef())
	o := newNoteObject(t, k, note{Title: "x"})
	raw, _ := json.Marshal(o)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)

	mutate := func(f func(map[string]any)) []byte {
		var c map[string]any
		_ = json.Unmarshal(raw, &c)
		f(c)
		b, _ := json.Marshal(c)
		return b
	}
	cases := map[string][]byte{
		"unknown top-level":   mutate(func(c map[string]any) { c["extra"] = map[string]any{} }),
		"unknown in meta":     mutate(func(c map[string]any) { c["meta"].(map[string]any)["state"] = "x" }),
		"unknown correlation": mutate(func(c map[string]any) { c["correlation"].(map[string]any)["tenant"] = "x" }),
		"bad id":              mutate(func(c map[string]any) { c["id"] = "not-a-ulid" }),
		"bad hash":            mutate(func(c map[string]any) { c["schema_hash"] = "ABC" }),
		"bad namespace":       mutate(func(c map[string]any) { c["namespace"] = "team/x" }),
		"data not object":     mutate(func(c map[string]any) { c["data"] = "x" }),
		"missing meta":        mutate(func(c map[string]any) { delete(c, "meta") }),
		"revision zero":       mutate(func(c map[string]any) { c["meta"].(map[string]any)["revision"] = 0 }),
		"bad tag":             mutate(func(c map[string]any) { c["tags"] = []string{"x"} }),
		"duplicate tag":       mutate(func(c map[string]any) { id := NewID(); c["tags"] = []string{id, id} }),
		"updated before created": mutate(func(c map[string]any) {
			c["meta"].(map[string]any)["updated_at"] = "2020-01-01T00:00:00Z"
		}),
		"duplicate key": []byte(strings.Replace(string(raw), `"kind":"note"`, `"kind":"note","kind":"note"`, 1)),
	}
	for name, b := range cases {
		if _, err := ParseObject(b); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := ParseObject(raw); err != nil {
		t.Fatal(err)
	}
}

func TestValidateObjectAgainstKind(t *testing.T) {
	k := MustKind[note](noteDef())
	base := newNoteObject(t, k, note{Title: "x"})
	if err := k.Compiled().ValidateObject(base); err != nil {
		t.Fatal(err)
	}

	cases := map[string]func(*Object){
		"unknown data property": func(o *Object) { o.Data = json.RawMessage(`{"title":"x","color":"red"}`) },
		"unknown nested property": func(o *Object) {
			o.Data = json.RawMessage(`{"title":"x","source":{"url":"u","host":"h"}}`)
		},
		"missing required":       func(o *Object) { o.Data = json.RawMessage(`{"body":"x"}`) },
		"wrong type":             func(o *Object) { o.Data = json.RawMessage(`{"title":3}`) },
		"unsafe number":          func(o *Object) { o.Data = json.RawMessage(`{"title":"x","n":1e400}`) },
		"kind mismatch":          func(o *Object) { o.Kind = "other" },
		"version mismatch":       func(o *Object) { o.KindVersion = 2 },
		"hash mismatch":          func(o *Object) { o.SchemaHash = strings.Repeat("0", 64) },
		"missing required corr":  func(o *Object) { o.Correlation.Project = "" },
		"disallowed correlation": func(o *Object) { o.Correlation.Agent = "a1" },
	}
	for name, mutate := range cases {
		o := base
		mutate(&o)
		if err := k.Compiled().ValidateObject(o); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	o := base
	o.Kind = "other"
	if err := k.Compiled().ValidateObject(o); !errors.Is(err, ErrKindMismatch) {
		t.Errorf("kind mismatch error = %v", err)
	}
	o = base
	o.Correlation.Task = "t1"
	if err := k.Compiled().ValidateObject(o); err != nil {
		t.Errorf("allowed correlation rejected: %v", err)
	}
}

func TestKindModel(t *testing.T) {
	k := MustKind[note](noteDef())
	if k.Ref().String() != "note/1" {
		t.Fatalf("ref %s", k.Ref())
	}
	v, err := k.Parse([]byte(`{"title":"a","body":"b"}`))
	if err != nil || v.Title != "a" || v.Body != "b" {
		t.Fatalf("parse: %+v %v", v, err)
	}
	if _, err := k.Parse([]byte(`{"title":"a","x":1}`)); err == nil {
		t.Fatal("parse accepted an unknown property")
	}
	if err := k.Validate(note{}); err == nil {
		t.Fatal("validate accepted an empty title")
	}
	raw, err := k.Marshal(note{Title: "t"})
	if err != nil || string(raw) != `{"title":"t"}` {
		t.Fatalf("marshal: %s %v", raw, err)
	}

	// A Go type that declares more than the schema cannot marshal through.
	type wider struct {
		Title string `json:"title"`
		Color string `json:"color"`
	}
	kw := MustKind[wider](noteDef())
	if _, err := kw.Marshal(wider{Title: "t", Color: "red"}); err == nil {
		t.Fatal("marshal accepted a property the schema does not declare")
	}

	defer func() {
		if recover() == nil {
			t.Fatal("MustKind did not panic on an invalid definition")
		}
	}()
	bad := noteDef()
	bad.Version = 0
	MustKind[note](bad)
}

func TestCompiledDefIsACopy(t *testing.T) {
	c, err := Compile(noteDef())
	if err != nil {
		t.Fatal(err)
	}
	d := c.Def()
	d.Edges[0].Targets[0] = "changed"
	d.Index.Filter[0] = "changed"
	if e, _ := c.Edge("related"); e.Targets[0] != "note" {
		t.Fatal("Def shares the edge targets")
	}
	if c.Def().Index.Filter[0] != "title" {
		t.Fatal("Def shares the index")
	}
	if !func() bool { e, _ := c.Edge("related"); return e.AllowsTarget("note") && !e.AllowsTarget("tag") }() {
		t.Fatal("AllowsTarget")
	}
}
