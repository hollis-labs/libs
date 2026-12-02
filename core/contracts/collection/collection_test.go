package collection_test

import (
	"encoding/json"
	"testing"

	"github.com/hollis-labs/libs/core/contracts/collection"
	"github.com/hollis-labs/libs/core/contracts/objects"
)

// The collection/1 definition hash. A published version never changes, so a
// change here needs a new Version.
const wantHash = "1cab58c4018357a22e019a46807a9a99c875944299dddff371be4997db9926a2"

func TestDefinitionHash(t *testing.T) {
	if got := collection.Kind.Hash(); got != wantHash {
		t.Fatalf("collection/1 hash = %s, want %s", got, wantHash)
	}
}

func TestDefinition(t *testing.T) {
	c := collection.Kind.Compiled()
	if c.Def().Lifecycle.Mutability != objects.Mutable {
		t.Fatal("collections are mutable")
	}
	e, ok := c.Edge(collection.EdgeContains)
	if !ok || !e.Ordered || e.Cardinality != objects.Many || e.Inverse != collection.EdgeCollections || !e.AllowsTarget("anything") {
		t.Fatalf("contains edge %+v", e)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, in := range []collection.Collection{
		{Name: "Reading list"},
		{Name: "Q1", Slug: "q1-plan", Description: "Everything for Q1."},
	} {
		raw, _ := json.Marshal(in)
		out, err := collection.Parse(raw)
		if err != nil || out != in {
			t.Fatalf("round trip %+v: %+v %v", in, out, err)
		}
	}
}

func TestValidate(t *testing.T) {
	for _, bad := range []collection.Collection{{}, {Name: "x", Slug: "Not A Slug"}} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%+v: expected an error", bad)
		}
	}
	if _, err := collection.Parse([]byte(`{"name":"x","items":[]}`)); err == nil {
		t.Error("unknown property accepted")
	}
}

func TestContainsData(t *testing.T) {
	for _, ok := range []string{"", "null", `{}`, `{"note":"pinned for review"}`} {
		if err := collection.ValidateContains([]byte(ok)); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{`{"note":""}`, `{"position":3}`, `[]`} {
		if err := collection.ValidateContains([]byte(bad)); err == nil {
			t.Errorf("%q: expected an error", bad)
		}
	}
	raw, _ := json.Marshal(collection.Contains{Note: "x"})
	if err := collection.ValidateContains(raw); err != nil {
		t.Fatal(err)
	}
}
