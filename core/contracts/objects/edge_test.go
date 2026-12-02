package objects

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const linkSchema = `{"type":"object","additionalProperties":false,"required":["weight"],
	"properties":{"weight":{"type":"number","minimum":0},"label":{"type":"string"}}}`

func edgeDataDef() KindDef {
	d := noteDef()
	d.Edges = append(d.Edges,
		EdgeSpec{Name: "weighted", Targets: []string{"note"}, Cardinality: Many, Schema: json.RawMessage(linkSchema)},
		EdgeSpec{Name: "optional", Targets: []string{Wildcard}, Cardinality: One,
			Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"why":{"type":"string"}}}`)},
	)
	return d
}

func TestEdgeDataSchema(t *testing.T) {
	c, err := Compile(edgeDataDef())
	if err != nil {
		t.Fatal(err)
	}
	ok := []struct{ edge, data string }{
		{"related", ""},
		{"related", "null"},
		{"weighted", `{"weight":0.5}`},
		{"weighted", `{"weight":1,"label":"x"}`},
		{"optional", ""},
		{"optional", `{}`},
		{"optional", `{"why":"because"}`},
	}
	for _, tc := range ok {
		if err := c.ValidateEdgeData(tc.edge, []byte(tc.data)); err != nil {
			t.Errorf("%s %q: %v", tc.edge, tc.data, err)
		}
	}
	bad := []struct{ edge, data, want string }{
		{"related", `{}`, "takes no data"},
		{"weighted", "", "weight"},
		{"weighted", `{"weight":-1}`, "minimum"},
		{"weighted", `{"weight":1,"extra":true}`, "extra"},
		{"weighted", `{"weight":1,"weight":2}`, "duplicate"},
		{"missing", `{}`, "declares no edge"},
	}
	for _, tc := range bad {
		err := c.ValidateEdgeData(tc.edge, []byte(tc.data))
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), tc.want) {
			t.Errorf("%s %q: error %v, want %q", tc.edge, tc.data, err, tc.want)
		}
	}
}

func TestEdgeSchemaRules(t *testing.T) {
	cases := map[string]string{
		"open":       `{"type":"object","properties":{"x":{"type":"string"}}}`,
		"not object": `{"type":"string"}`,
		"open child": `{"type":"object","additionalProperties":false,"properties":{"x":{"type":"object"}}}`,
	}
	for name, s := range cases {
		d := noteDef()
		d.Edges[0].Schema = json.RawMessage(s)
		if err := d.Validate(); err == nil || !strings.Contains(err.Error(), "edge related") {
			t.Errorf("%s: error %v", name, err)
		}
	}
	// The meta-schema refuses a schema that is not a JSON object.
	raw, _ := json.Marshal(noteDef())
	raw = []byte(strings.Replace(string(raw), `"ordered":true`, `"ordered":true,"schema":"x"`, 1))
	if _, err := ParseKindDef(raw); err == nil {
		t.Error("meta-schema accepted a string edge schema")
	}
}

func TestEdgeSchemaHashAndCopy(t *testing.T) {
	plain, _ := noteDef().Hash()
	d := noteDef()
	d.Edges[0].Schema = json.RawMessage{}
	if h, _ := d.Hash(); h != plain {
		t.Fatal("an empty edge schema changed the hash")
	}
	withData, err := edgeDataDef().Hash()
	if err != nil || withData == plain {
		t.Fatalf("edge schemas should change the hash: %v", err)
	}
	// Formatting of the edge schema does not change the hash.
	re := edgeDataDef()
	re.Edges[1].Schema = json.RawMessage(strings.Join(strings.Fields(linkSchema), " "))
	if h, _ := re.Hash(); h != withData {
		t.Fatal("edge schema formatting changed the hash")
	}
	raw, _ := json.Marshal(edgeDataDef())
	parsed, err := ParseKindDef(raw)
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := parsed.Hash(); h != withData {
		t.Fatal("round trip changed the hash")
	}

	c, _ := Compile(edgeDataDef())
	e, _ := c.Edge("weighted")
	e.Schema[0] = 'X'
	if e2, _ := c.Edge("weighted"); e2.Schema[0] != '{' {
		t.Fatal("Edge shares the schema")
	}
	def := c.Def()
	def.Edges[1].Schema[0] = 'X'
	if c.Def().Edges[1].Schema[0] != '{' {
		t.Fatal("Def shares the edge schema")
	}
}

func TestTombstonedBy(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	k := MustKind[note](noteDef())
	o, err := k.Encode(Object{
		ID: NewID(), Namespace: "project/p1/notes", Correlation: Correlation{Project: "p1"},
		Meta: Meta{CreatedAt: now, UpdatedAt: now, Revision: 1, TombstonedAt: &now, TombstonedBy: "agent:x"},
	}, note{Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(o)
	if !strings.Contains(string(raw), `"tombstoned_by":"agent:x"`) {
		t.Fatalf("envelope %s", raw)
	}
	back, err := ParseObject(raw)
	if err != nil || back.Meta.TombstonedBy != "agent:x" {
		t.Fatalf("parse: %+v %v", back.Meta, err)
	}
	o.Meta.TombstonedAt = nil
	if err := o.Validate(); err == nil {
		t.Fatal("tombstoned_by without tombstoned_at accepted")
	}
	o.Meta.TombstonedBy = ""
	if err := o.Validate(); err != nil {
		t.Fatalf("live object: %v", err)
	}
}
