package tag_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/hollis-labs/libs/core/contracts/objects"
	"github.com/hollis-labs/libs/core/contracts/tag"
)

// The tag/1 definition hash. Changing the definition changes it; a published
// version never changes, so a change here needs a new Version instead.
const wantHash = "5ec9a690932315da2be876ae21ebab4632b924fc7f55e88682bcc4662d34894e"

func TestDefinitionHash(t *testing.T) {
	if got := tag.Kind.Hash(); got != wantHash {
		t.Fatalf("tag/1 hash = %s, want %s", got, wantHash)
	}
	h, err := tag.Definition().Hash()
	if err != nil || h != wantHash {
		t.Fatalf("Definition().Hash() = %s, %v", h, err)
	}
}

func TestRoundTrip(t *testing.T) {
	in := tag.Tag{Name: "Shared services", Slug: "shared-services", Description: "Work on shared services", Color: "zinc"}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := tag.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("round trip: %+v != %+v", out, in)
	}

	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	o, err := tag.Kind.Encode(objects.Object{
		ID:        objects.NewID(),
		Namespace: "system/tags",
		Meta:      objects.Meta{CreatedAt: now, UpdatedAt: now, Revision: 1},
	}, in)
	if err != nil {
		t.Fatal(err)
	}
	envelope, _ := json.Marshal(o)
	parsed, err := objects.ParseObject(envelope)
	if err != nil {
		t.Fatal(err)
	}
	back, err := tag.Kind.Decode(parsed)
	if err != nil || back != in {
		t.Fatalf("decode: %+v %v", back, err)
	}

	r := objects.NewRegistry()
	if _, err := r.Register(tag.Definition(), objects.SourceCode); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateObject(parsed); err != nil {
		t.Fatal(err)
	}
	parsed.Correlation.Project = "p"
	if err := r.ValidateObject(parsed); err == nil {
		t.Fatal("tag accepted a correlation ID")
	}
}

func TestValidate(t *testing.T) {
	good := []tag.Tag{
		{Name: "a", Slug: "a"},
		{Name: "Shared", Slug: "shared-services-2", Color: "#0a0b0c"},
	}
	for _, g := range good {
		if err := g.Validate(); err != nil {
			t.Errorf("%+v: %v", g, err)
		}
	}
	bad := []tag.Tag{
		{Slug: "a"},
		{Name: "a"},
		{Name: "a", Slug: "Has Space"},
		{Name: "a", Slug: "-lead"},
		{Name: "a", Slug: "a", Color: "#FFF"},
	}
	for _, b := range bad {
		if err := b.Validate(); err == nil {
			t.Errorf("%+v: expected an error", b)
		}
	}
	for _, raw := range []string{
		`{"name":"a","slug":"a","state":"x"}`,
		`{"name":"a","slug":"a","extra":{}}`,
		`{"name":"a","slug":"a","slug":"b"}`,
	} {
		if _, err := tag.Parse([]byte(raw)); err == nil {
			t.Errorf("%s: expected an error", raw)
		}
	}
}

func TestDefinition(t *testing.T) {
	d := tag.Kind.Def()
	if d.Lifecycle.Mutability != objects.Mutable || len(d.Index.Filter) != 1 || d.Index.Filter[0] != "slug" {
		t.Fatalf("definition %+v", d)
	}
}
