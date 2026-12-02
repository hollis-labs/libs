package objects

import (
	"encoding/json"
	"strings"
	"testing"
)

const noteSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["title"],
  "properties": {
    "title": {"type": "string", "minLength": 1},
    "body": {"type": "string"},
    "source": {
      "type": "object",
      "additionalProperties": false,
      "properties": {"url": {"type": "string"}}
    }
  }
}`

func noteDef() KindDef {
	return KindDef{
		Name:      "note",
		Version:   1,
		Schema:    json.RawMessage(noteSchema),
		Lifecycle: Lifecycle{Mutability: Revisioned, Retention: RetentionKeep},
		Index: Index{
			Filter:   []string{"title"},
			Fulltext: []FulltextField{{Field: "title", Weight: 1}, {Field: "body", Weight: 0.4}},
			Embed:    []string{"body"},
		},
		Edges: []EdgeSpec{
			{Name: "related", Targets: []string{"note"}, Cardinality: Many, Inverse: "related", Ordered: true},
		},
		Correlation: CorrelationRule{
			Required: []CorrelationField{CorrelationProject},
			Allowed:  []CorrelationField{CorrelationTask, CorrelationSession},
		},
	}
}

func lifecycleDef() KindDef {
	return KindDef{
		Name:        "task-lifecycle",
		Version:     1,
		Parent:      "note",
		Cardinality: One,
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,
			"properties":{"status":{"enum":["open","done"]},"due":{"type":"string"}}}`),
		Lifecycle: Lifecycle{Mutability: Mutable, Retention: "ttl:720h", Decay: &Decay{HalfLife: "168h", Floor: 0.1}},
		Index:     Index{Filter: []string{"status"}},
	}
}

func TestKindDefValid(t *testing.T) {
	for _, d := range []KindDef{noteDef(), lifecycleDef()} {
		if err := d.Validate(); err != nil {
			t.Fatalf("%s: %v", d.Ref(), err)
		}
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := ParseKindDef(raw)
		if err != nil {
			t.Fatalf("parse %s: %v", d.Ref(), err)
		}
		h1, _ := d.Hash()
		h2, _ := parsed.Hash()
		if h1 != h2 {
			t.Fatalf("round trip changed hash: %s != %s", h1, h2)
		}
	}
	ttl, ok := lifecycleDef().Lifecycle.TTL()
	if !ok || ttl.Hours() != 720 {
		t.Fatalf("TTL = %v, %v", ttl, ok)
	}
	if _, ok := noteDef().Lifecycle.TTL(); ok {
		t.Fatal("keep has no TTL")
	}
}

func TestKindDefInvalid(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*KindDef)
		want   string
	}{
		{"bad name", func(d *KindDef) { d.Name = "Note" }, "name"},
		{"version zero", func(d *KindDef) { d.Version = 0 }, "version"},
		{"own parent", func(d *KindDef) { d.Parent = "note"; d.Cardinality = One }, "own parent"},
		{"bad parent", func(d *KindDef) { d.Parent = "No"; d.Cardinality = One }, "parent"},
		{"child without cardinality", func(d *KindDef) { d.Parent = "doc" }, "cardinality"},
		{"cardinality on root", func(d *KindDef) { d.Cardinality = Many }, "cardinality"},
		{"bad mutability", func(d *KindDef) { d.Lifecycle.Mutability = "frozen" }, "mutability"},
		{"bad retention", func(d *KindDef) { d.Lifecycle.Retention = "forever" }, "retention"},
		{"bad ttl", func(d *KindDef) { d.Lifecycle.Retention = "ttl:30d" }, "ttl"},
		{"zero ttl", func(d *KindDef) { d.Lifecycle.Retention = "ttl:0s" }, "ttl"},
		{"bad half life", func(d *KindDef) { d.Lifecycle.Decay = &Decay{HalfLife: "week", Floor: 0} }, "half_life"},
		{"floor one", func(d *KindDef) { d.Lifecycle.Decay = &Decay{HalfLife: "1h", Floor: 1} }, "floor"},
		{"missing schema", func(d *KindDef) { d.Schema = nil }, "schema"},
		{"schema not object type", func(d *KindDef) { d.Schema = json.RawMessage(`{"type":"string"}`) }, "root"},
		{"open root", func(d *KindDef) {
			d.Schema = json.RawMessage(`{"type":"object","properties":{"title":{"type":"string"}}}`)
		}, "additionalProperties"},
		{"open nested", func(d *KindDef) {
			d.Schema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"title":{"type":"string"},"x":{"type":"object"}}}`)
		}, "#/properties/x"},
		{"free-form bag", func(d *KindDef) {
			d.Schema = json.RawMessage(`{"type":"object","additionalProperties":{}}`)
		}, "additionalProperties"},
		{"other draft", func(d *KindDef) {
			d.Schema = json.RawMessage(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","additionalProperties":false}`)
		}, "$schema"},
		{"remote ref", func(d *KindDef) {
			d.Schema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"title":{"$ref":"https://example.com/s.json"}}}`)
		}, "remote"},
		{"unknown index field", func(d *KindDef) { d.Index.Filter = []string{"missing"} }, "not a property"},
		{"nested index field", func(d *KindDef) { d.Index.Filter = []string{"source.host"} }, "not a property"},
		{"repeated index field", func(d *KindDef) { d.Index.Embed = []string{"body", "body"} }, "twice"},
		{"zero weight", func(d *KindDef) { d.Index.Fulltext[0].Weight = 0 }, "weight"},
		{"reserved edge", func(d *KindDef) { d.Edges[0].Name = ExtendsEdge }, "reserved"},
		{"duplicate edge", func(d *KindDef) { d.Edges = append(d.Edges, d.Edges[0]) }, "twice"},
		{"no targets", func(d *KindDef) { d.Edges[0].Targets = nil }, "target"},
		{"wildcard mixed", func(d *KindDef) { d.Edges[0].Targets = []string{"*", "note"} }, "only target"},
		{"bad target", func(d *KindDef) { d.Edges[0].Targets = []string{"Note"} }, "target"},
		{"ordered one", func(d *KindDef) { d.Edges[0].Cardinality = One }, "ordered"},
		{"bad edge cardinality", func(d *KindDef) { d.Edges[0].Cardinality = "few" }, "cardinality"},
		{"bad inverse", func(d *KindDef) { d.Edges[0].Inverse = "Related" }, "inverse"},
		{"unknown correlation", func(d *KindDef) { d.Correlation.Allowed = []CorrelationField{"tenant"} }, "correlation"},
		{"correlation twice", func(d *KindDef) {
			d.Correlation.Allowed = []CorrelationField{CorrelationProject}
		}, "twice"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := noteDef()
			tc.mutate(&d)
			err := d.Validate()
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
			if _, err := Compile(d); err == nil {
				t.Fatal("Compile accepted an invalid definition")
			}
		})
	}
}

func TestParseKindDefStrict(t *testing.T) {
	good := `{"name":"n","version":1,"schema":{"type":"object","additionalProperties":false},
		"lifecycle":{"mutability":"mutable","retention":"keep"}}`
	if _, err := ParseKindDef([]byte(good)); err != nil {
		t.Fatal(err)
	}
	bad := map[string]string{
		"unknown top-level":    `{"name":"n","version":1,"extra":{},"schema":{"type":"object","additionalProperties":false},"lifecycle":{"mutability":"mutable","retention":"keep"}}`,
		"unknown in lifecycle": `{"name":"n","version":1,"schema":{"type":"object","additionalProperties":false},"lifecycle":{"mutability":"mutable","retention":"keep","state":"x"}}`,
		"unknown in edge":      `{"name":"n","version":1,"schema":{"type":"object","additionalProperties":false},"lifecycle":{"mutability":"mutable","retention":"keep"},"edges":[{"name":"e","targets":["*"],"cardinality":"one","weight":1}]}`,
		"missing lifecycle":    `{"name":"n","version":1,"schema":{"type":"object","additionalProperties":false}}`,
		"duplicate key":        `{"name":"n","name":"m","version":1,"schema":{"type":"object","additionalProperties":false},"lifecycle":{"mutability":"mutable","retention":"keep"}}`,
		"string version":       `{"name":"n","version":"1","schema":{"type":"object","additionalProperties":false},"lifecycle":{"mutability":"mutable","retention":"keep"}}`,
		"trailing data":        good + `{}`,
	}
	for name, raw := range bad {
		if _, err := ParseKindDef([]byte(raw)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestMetaSchemaIsValidSchema(t *testing.T) {
	for _, raw := range [][]byte{MetaSchema(), EnvelopeSchema()} {
		if _, err := compileSchema(raw); err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		// The meta-schema's "schema" and each edge's "schema" (JSON
		// Schemas) and the envelope's "data" are checked against their own
		// schemas; everything else in both is closed.
		if props, ok := m["properties"].(map[string]any); ok {
			delete(props, "schema")
			delete(props, "data")
			if edges, ok := props["edges"].(map[string]any); ok {
				items := edges["items"].(map[string]any)
				delete(items["properties"].(map[string]any), "schema")
			}
		}
		if err := checkClosed("#", m); err != nil {
			t.Fatalf("meta-schema itself must be closed: %v", err)
		}
	}
}

func TestHashStable(t *testing.T) {
	d := noteDef()
	h1, err := d.Hash()
	if err != nil {
		t.Fatal(err)
	}
	if len(h1) != 64 {
		t.Fatalf("hash %q is not 64 hex digits", h1)
	}

	// Formatting and key order of the schema do not change the hash.
	reordered := d
	reordered.Schema = json.RawMessage(`{"properties":{"source":{"properties":{"url":{"type":"string"}},
		"additionalProperties":false,"type":"object"},"body":{"type":"string"},"title":{"minLength":1,"type":"string"}},
		"required":["title"],"additionalProperties":false,"type":"object",
		"$schema":"https://json-schema.org/draft/2020-12/schema"}`)
	if h, _ := reordered.Hash(); h != h1 {
		t.Fatalf("reordered schema changed hash: %s != %s", h, h1)
	}

	// Empty lists hash like absent ones.
	empty := lifecycleDef()
	he, _ := empty.Hash()
	empty.Edges = []EdgeSpec{}
	empty.Correlation = CorrelationRule{Required: []CorrelationField{}}
	empty.Index.Embed = []string{}
	if h, _ := empty.Hash(); h != he {
		t.Fatalf("empty lists changed hash: %s != %s", h, he)
	}

	// Parsing a JSON document with another key order gives the same hash.
	raw, _ := json.Marshal(d)
	var generic map[string]any
	_ = json.Unmarshal(raw, &generic)
	indented, _ := json.MarshalIndent(generic, "", "    ")
	parsed, err := ParseKindDef(indented)
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := parsed.Hash(); h != h1 {
		t.Fatalf("re-encoded definition changed hash: %s != %s", h, h1)
	}

	// Any change of content changes the hash.
	for name, mutate := range map[string]func(*KindDef){
		"version":    func(d *KindDef) { d.Version = 2 },
		"mutability": func(d *KindDef) { d.Lifecycle.Mutability = AppendOnly },
		"weight":     func(d *KindDef) { d.Index.Fulltext[1].Weight = 0.5 },
		"edge order": func(d *KindDef) { d.Edges[0].Ordered = false },
		"schema": func(d *KindDef) {
			d.Schema = json.RawMessage(strings.Replace(noteSchema, `"minLength": 1`, `"minLength": 2`, 1))
		},
	} {
		c := noteDef()
		mutate(&c)
		if h, err := c.Hash(); err != nil || h == h1 {
			t.Errorf("%s: hash %s (err %v) should differ from %s", name, h, err, h1)
		}
	}
}

func TestHashAlgorithmGolden(t *testing.T) {
	// A fixed definition and its hash. If this changes, every recorded
	// schema_hash changes: that needs a new HashAlgorithm, not an edit here.
	d := KindDef{
		Name:      "golden",
		Version:   1,
		Schema:    json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"a":{"type":"string"}}}`),
		Lifecycle: Lifecycle{Mutability: Mutable, Retention: RetentionKeep},
	}
	const want = "e8a99ba9520a0f6f12f7787ae30a7055f8909ebc7a18a1f88f9ce6343dccbb96"
	got, err := d.Hash()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("golden hash = %s, want %s", got, want)
	}
}
