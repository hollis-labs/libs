package content

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Item is one piece of content as observed from a source, in one revision.
type Item struct {
	// ID is the item's stable identifier, assigned by the system that stores it.
	ID string `json:"id"`
	// Source names where the item was observed.
	Source Source `json:"source"`
	// Type is the item's content type, for example "article", "video",
	// "note" or "conversation". Values are chosen by producers.
	Type  string `json:"type"`
	Title string `json:"title,omitempty"`
	// Text is the item's body.
	Text string `json:"text,omitempty"`
	// TextFormat is the media type of Text, for example "text/plain" or
	// "text/markdown". Empty means plain text.
	TextFormat string `json:"text_format,omitempty"`
	// Attachments are content-addressed references to media, in order.
	Attachments []AttachmentRef `json:"attachments,omitempty"`
	Provenance  Provenance      `json:"provenance"`
	// Facets are classification results recorded against the item.
	Facets   []Facet  `json:"facets,omitempty"`
	Revision Revision `json:"revision"`
}

// Source identifies where and when an item was observed.
type Source struct {
	// Kind is the kind of source, for example "web", "youtube", "filesystem"
	// or "chat".
	Kind string `json:"kind"`
	// Instance names one configured source of that kind (an account, a
	// directory, a feed).
	Instance string `json:"instance,omitempty"`
	// ExternalID is the item's identifier within the source.
	ExternalID string    `json:"external_id"`
	ObservedAt time.Time `json:"observed_at"`
}

// AdapterVersion names a piece of code and its version, so an observation can
// be traced to what produced it.
type AdapterVersion struct {
	Adapter string `json:"adapter"`
	Version string `json:"version"`
}

// Provenance records how an item was produced.
type Provenance struct {
	// Adapter is the source adapter that observed the item.
	Adapter AdapterVersion `json:"adapter"`
	// Canonicalizer, when set, is what derived CanonicalURL or Locator.
	Canonicalizer AdapterVersion `json:"canonicalizer,omitempty"`
	// SubmittedURL is the address a client submitted, if any.
	SubmittedURL string `json:"submitted_url,omitempty"`
	// CanonicalURL is the normalized address, if any.
	CanonicalURL string `json:"canonical_url,omitempty"`
	// Locator is a source-native locator (a path, a message id) for items
	// without a URL.
	Locator string `json:"locator,omitempty"`
	// Producer names the system or client that submitted the item.
	Producer string `json:"producer,omitempty"`
}

// Facet is one classification result.
type Facet struct {
	// Name is the facet, for example "topic" or "intent".
	Name  string `json:"name"`
	Value string `json:"value"`
	// Confidence is in [0, 1]; zero means not reported.
	Confidence float64 `json:"confidence,omitempty"`
	// Classifier is what produced the result.
	Classifier AdapterVersion `json:"classifier"`
	DecidedAt  time.Time      `json:"decided_at"`
}

// Revision identifies one immutable version of an item.
type Revision struct {
	// ID is the revision's identifier, assigned by the store.
	ID string `json:"id,omitempty"`
	// Number counts revisions of the item from 1.
	Number int `json:"number"`
	// Digest is the content digest of this revision (see [DigestText]).
	Digest     string    `json:"digest,omitempty"`
	ObservedAt time.Time `json:"observed_at"`
}

// AttachmentRef places a content-addressed media object in an item. Position
// is zero-based and is the sole ordering key.
type AttachmentRef struct {
	Digest    ContentDigest  `json:"digest"`
	Kind      MediaKind      `json:"kind"`
	Role      AttachmentRole `json:"role"`
	Position  int            `json:"position"`
	MediaType string         `json:"media_type,omitempty"`
	ByteSize  int64          `json:"byte_size,omitempty"`
	Name      string         `json:"name,omitempty"`
	Caption   string         `json:"caption,omitempty"`
	// SourceURL is where the bytes were obtained, if anywhere.
	SourceURL string `json:"source_url,omitempty"`
}

// Validate reports every structural problem with the item, joined, or nil.
func (it Item) Validate() error {
	var errs []error
	if strings.TrimSpace(it.Source.Kind) == "" {
		errs = append(errs, errors.New("source.kind is required"))
	}
	if strings.TrimSpace(it.Source.ExternalID) == "" {
		errs = append(errs, errors.New("source.external_id is required"))
	}
	if it.Source.ObservedAt.IsZero() {
		errs = append(errs, errors.New("source.observed_at is required"))
	}
	if strings.TrimSpace(it.Type) == "" {
		errs = append(errs, errors.New("type is required"))
	}
	if it.Revision.Number < 1 {
		errs = append(errs, errors.New("revision.number must be at least 1"))
	}
	for i, a := range it.Attachments {
		if _, err := a.Digest.Normalized(); err != nil {
			errs = append(errs, fmt.Errorf("attachments[%d].digest: %w", i, err))
		}
		if !a.Kind.Valid() {
			errs = append(errs, fmt.Errorf("attachments[%d].kind %q is not a media kind", i, a.Kind))
		}
		if !a.Role.Valid() {
			errs = append(errs, fmt.Errorf("attachments[%d].role %q is not an attachment role", i, a.Role))
		}
		if a.Position != i {
			errs = append(errs, fmt.Errorf("attachments[%d].position is %d; positions must be 0..n-1 in order", i, a.Position))
		}
	}
	for i, f := range it.Facets {
		if strings.TrimSpace(f.Name) == "" {
			errs = append(errs, fmt.Errorf("facets[%d].name is required", i))
		}
		if f.Confidence < 0 || f.Confidence > 1 {
			errs = append(errs, fmt.Errorf("facets[%d].confidence %v is outside [0, 1]", i, f.Confidence))
		}
	}
	return errors.Join(errs...)
}
