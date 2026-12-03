package comment_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/hollis-labs/libs/core/contracts/comment"
	"github.com/hollis-labs/libs/core/contracts/objects"
)

// The comment/1 definition hash. Changing the definition changes it; a
// published version never changes, so a change here needs a new Version.
const wantHash = "af463f4ed709cddf276bca55a987aefac93757b58916a2ba04841897893c2ccb"

// The comment/2 definition hash.
const wantHashV2 = "293a702ceef5164771bcbfc36929c177fae143739e69aae972c7b4c99db63ae3"

func TestDefinitionHash(t *testing.T) {
	if got := comment.KindV1.Hash(); got != wantHash {
		t.Fatalf("comment/1 hash = %s, want %s", got, wantHash)
	}
	if got := comment.Kind.Hash(); got != wantHashV2 {
		t.Fatalf("comment/2 hash = %s, want %s", got, wantHashV2)
	}
}

func TestDefinition(t *testing.T) {
	c := comment.Kind.Compiled()
	if c.Def().Lifecycle.Mutability != objects.Revisioned {
		t.Fatal("comments are revisioned")
	}
	on, ok := c.Edge(comment.EdgeOn)
	if !ok {
		t.Fatal("no on edge")
	}
	if on.Inverse != comment.EdgeComments || on.Cardinality != objects.One || !on.AllowsTarget("anything") {
		t.Fatalf("on edge %+v", on)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, in := range []comment.Comment{
		{Body: "Looks good."},
		{Body: "**bold**", Format: comment.Markdown},
		{Body: "plain", Format: comment.PlainText},
	} {
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		out, err := comment.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if out != in {
			t.Fatalf("round trip: %+v != %+v", out, in)
		}

		now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
		o, err := comment.Kind.Encode(objects.Object{
			ID:          objects.NewID(),
			Namespace:   "project/p1/comments",
			Correlation: objects.Correlation{Project: "p1", Task: "t1"},
			Meta:        objects.Meta{CreatedAt: now, UpdatedAt: now, CreatedBy: "agent:x", Revision: 3},
		}, in)
		if err != nil {
			t.Fatal(err)
		}
		envelope, _ := json.Marshal(o)
		parsed, err := objects.ParseObject(envelope)
		if err != nil {
			t.Fatal(err)
		}
		back, err := comment.Kind.Decode(parsed)
		if err != nil || back != in {
			t.Fatalf("decode: %+v %v", back, err)
		}
	}
}

func TestValidate(t *testing.T) {
	for _, bad := range []comment.Comment{
		{},
		{Body: "x", Format: "html"},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%+v: expected an error", bad)
		}
	}
	for _, raw := range []string{
		`{"body":"x","resolved":true}`,
		`{"body":"x","author":"me"}`,
		`{"format":"markdown"}`,
		`{"body":1}`,
	} {
		if _, err := comment.Parse([]byte(raw)); err == nil {
			t.Errorf("%s: expected an error", raw)
		}
	}
}

func TestVersions(t *testing.T) {
	v1, v2 := comment.DefinitionV1(), comment.Definition()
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
	for _, d := range []objects.KindDef{comment.DefinitionV1(), comment.Definition()} {
		if _, err := reg.Register(d, objects.SourceCode); err != nil {
			t.Fatal(err)
		}
	}
	if e, err := reg.Latest(comment.Name); err != nil || e.Kind.Ref().Version != 2 {
		t.Fatalf("latest: %v %v", e.Kind.Ref(), err)
	}
	if comment.Kind.Hash() == comment.KindV1.Hash() {
		t.Fatal("same hash")
	}
}
