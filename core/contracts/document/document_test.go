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

// The document/2 definition hash.
const wantHashV2 = "0f921ae1878d6ed704f2bd2af5276cc5fd7ad9985869940c48fd7182376ac68f"

func TestDefinitionHash(t *testing.T) {
	if got := document.KindV1.Hash(); got != wantHash {
		t.Fatalf("document/1 hash = %s, want %s", got, wantHash)
	}
	if got := document.Kind.Hash(); got != wantHashV2 {
		t.Fatalf("document/2 hash = %s, want %s", got, wantHashV2)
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

func TestVersions(t *testing.T) {
	v1, v2 := document.DefinitionV1(), document.Definition()
	if v1.Version != 1 || v2.Version != 2 || len(v1.Index.Embed) != 0 ||
		len(v2.Index.Embed) != 1 || v2.Index.Embed[0] != "body" {
		t.Fatalf("versions: %+v / %+v", v1, v2)
	}
	// Version 2 is version 1 with index.embed, nothing else.
	v2.Version, v2.Index.Embed = 1, nil
	h1, _ := v1.Hash()
	if h, _ := v2.Hash(); h != h1 {
		t.Fatal("version 2 differs from version 1 beyond version and index.embed")
	}
	reg := objects.NewRegistry()
	for _, d := range []objects.KindDef{document.DefinitionV1(), document.Definition()} {
		if _, err := reg.Register(d, objects.SourceCode); err != nil {
			t.Fatal(err)
		}
	}
	if e, err := reg.Latest(document.Name); err != nil || e.Kind.Ref().Version != 2 {
		t.Fatalf("latest: %v %v", e.Kind.Ref(), err)
	}
	if document.Kind.Hash() == document.KindV1.Hash() {
		t.Fatal("same hash")
	}
}
