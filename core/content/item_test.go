package content

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func validItem() Item {
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	return Item{
		ID:     "item-1",
		Source: Source{Kind: "web", Instance: "browser", ExternalID: "https://example.com/a", ObservedAt: at},
		Type:   "article",
		Title:  "A",
		Text:   "Body",
		Attachments: []AttachmentRef{
			{Digest: DigestBytes([]byte("img")), Kind: MediaImage, Role: AttachmentHero, Position: 0, MediaType: "image/png"},
		},
		Provenance: Provenance{Adapter: AdapterVersion{Adapter: "web", Version: "1"}, CanonicalURL: "https://example.com/a"},
		Facets:     []Facet{{Name: "topic", Value: "go", Confidence: 0.9, Classifier: AdapterVersion{Adapter: "rules", Version: "1"}, DecidedAt: at}},
		Revision:   Revision{Number: 1, Digest: DigestText("Body"), ObservedAt: at},
	}
}

func TestItemValidate(t *testing.T) {
	if err := validItem().Validate(); err != nil {
		t.Fatalf("valid item rejected: %v", err)
	}
	it := validItem()
	it.Source.Kind = ""
	it.Revision.Number = 0
	it.Attachments[0].Position = 3
	it.Attachments[0].Digest.Value = "nope"
	it.Facets[0].Confidence = 2
	err := it.Validate()
	if err == nil {
		t.Fatal("invalid item accepted")
	}
	for _, want := range []string{"source.kind", "revision.number", "attachments[0].position", "attachments[0].digest", "facets[0].confidence"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not mention %s", err, want)
		}
	}
}

func TestItemJSONRoundTrip(t *testing.T) {
	in := validItem()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"source":{"kind":"web","instance":"browser","external_id":`, `"observed_at":`, `"attachments":[{"digest":{"algorithm":"sha256"`, `"facets":[`, `"revision":{"number":1`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("JSON %s lacks %s", raw, key)
		}
	}
	var out Item
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Source != in.Source || out.Revision != in.Revision || out.Attachments[0] != in.Attachments[0] {
		t.Fatalf("round trip changed item: %+v", out)
	}
}
