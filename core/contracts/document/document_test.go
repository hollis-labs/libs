package document_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hollis-labs/libs/core/contracts/document"
	"github.com/hollis-labs/libs/core/contracts/objects"
)

// The document/1 definition hash. A published version never changes, so a
// change here needs a new Version.
const wantHash = "722c943a773bded952168d11c3b6849c7bad8ca73571a515aafb2bf6db7e5dab"

func TestDefinitionHash(t *testing.T) {
	if got := document.Kind.Hash(); got != wantHash {
		t.Fatalf("document/1 hash = %s, want %s", got, wantHash)
	}
}

func TestDefinition(t *testing.T) {
	c := document.Kind.Compiled()
	if c.Def().Lifecycle.Mutability != objects.Revisioned {
		t.Fatal("documents are revisioned")
	}
	e, ok := c.Edge(document.EdgeSupersedes)
	if !ok || e.Cardinality != objects.One || e.Inverse != document.EdgeSupersededBy || !e.AllowsTarget(document.Name) || e.AllowsTarget("post") {
		t.Fatalf("supersedes %+v", e)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, in := range []document.Document{
		{Title: "T", Body: "B"},
		{Title: "ADR 12", Summary: "Pick Postgres.", Body: "# ADR\n...", Format: document.Markdown,
			DocType: "adr", Source: "agent", SourceURI: "https://example.com/adr-12.md"},
	} {
		raw, _ := json.Marshal(in)
		out, err := document.Parse(raw)
		if err != nil || out != in {
			t.Fatalf("round trip %+v: %+v %v", in, out, err)
		}
	}
}

func TestValidate(t *testing.T) {
	for _, bad := range []document.Document{
		{Body: "b"},
		{Title: "t"},
		{Title: "t", Body: "b", DocType: "ADR"},
		{Title: "t", Body: "b", Source: "has space"},
		{Title: strings.Repeat("x", 501), Body: "b"},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%+v: expected an error", bad)
		}
	}
	if _, err := document.Parse([]byte(`{"title":"t","body":"b","frontmatter":{}}`)); err == nil {
		t.Error("unknown property accepted")
	}
}
