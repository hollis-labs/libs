package attachment_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hollis-labs/libs/core/contracts/attachment"
	"github.com/hollis-labs/libs/core/contracts/objects"
)

// The attachment/1 definition hash. A published version never changes, so a
// change here needs a new Version.
const wantHash = "47609d95609b6424ab0d460e6ed33e55acd0abcf8e788eaeea3fa3c0c976d747"

var sum = strings.Repeat("ab", 32)

func TestDefinitionHash(t *testing.T) {
	if got := attachment.Kind.Hash(); got != wantHash {
		t.Fatalf("attachment/1 hash = %s, want %s", got, wantHash)
	}
}

func TestDefinition(t *testing.T) {
	c := attachment.Kind.Compiled()
	if c.Def().Lifecycle.Mutability != objects.AppendOnly {
		t.Fatal("attachments are append-only")
	}
	e, ok := c.Edge(attachment.EdgeAttachedTo)
	if !ok || e.Cardinality != objects.Many || e.Ordered || e.Inverse != attachment.EdgeAttachments || !e.AllowsTarget("document") {
		t.Fatalf("attached_to %+v", e)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, in := range []attachment.Attachment{
		{URI: "s3://b/k", MediaType: "image/png", Size: 0, SHA256: sum},
		{URI: "blob:01J", MediaType: "application/vnd.api+json", Size: 1 << 40, SHA256: sum, Name: "a.json", Description: "d"},
	} {
		raw, _ := json.Marshal(in)
		out, err := attachment.Parse(raw)
		if err != nil || out != in {
			t.Fatalf("round trip %+v: %+v %v", in, out, err)
		}
	}
}

func TestValidate(t *testing.T) {
	good := attachment.Attachment{URI: "s3://b/k", MediaType: "text/plain", Size: 3, SHA256: sum}
	for name, mutate := range map[string]func(*attachment.Attachment){
		"no uri":           func(a *attachment.Attachment) { a.URI = "" },
		"bad media type":   func(a *attachment.Attachment) { a.MediaType = "text" },
		"upper media type": func(a *attachment.Attachment) { a.MediaType = "Text/Plain" },
		"params":           func(a *attachment.Attachment) { a.MediaType = "text/plain; charset=utf-8" },
		"negative size":    func(a *attachment.Attachment) { a.Size = -1 },
		"short sha":        func(a *attachment.Attachment) { a.SHA256 = "abc" },
		"upper sha":        func(a *attachment.Attachment) { a.SHA256 = strings.ToUpper(sum) },
	} {
		a := good
		mutate(&a)
		if err := a.Validate(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	for _, raw := range []string{
		`{"uri":"u","media_type":"text/plain","sha256":"` + sum + `"}`,
		`{"uri":"u","media_type":"text/plain","size":1,"sha256":"` + sum + `","bytes":"aGk="}`,
	} {
		if _, err := attachment.Parse([]byte(raw)); err == nil {
			t.Errorf("%s: expected an error", raw)
		}
	}
}
