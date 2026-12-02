// Package attachment is the attachment kind, version 1: a reference to a
// blob stored elsewhere (its locator, media type, size and SHA-256), never
// the bytes themselves.
//
// The schema is embedded as schemas/attachment-1.json. Attachments are
// append-only: a blob does not change, so new bytes are a new attachment.
// They are kept until deleted, filtered by media_type and sha256, and
// searched by name and description.
//
// # Attaching
//
// The design reads "* —attachment→ attachment": any kind may have
// attachments. An edge spec is declared on its source kind, and a
// wildcard source cannot be declared on every kind without a new version of
// each. So the edge is declared on the attachment, pointing at its subject:
// "attached_to" to any kind ([objects.Wildcard]), cardinality many so one
// blob can serve several objects. The subject reads its attachments through
// the inverse, "attachments" — the same way a subject reads its comments.
package attachment

import (
	_ "embed"
	"slices"

	"github.com/hollis-labs/libs/core/contracts/objects"
)

const (
	// Name is the kind name.
	Name = "attachment"
	// Version is the kind version this package defines.
	Version = 1
	// EdgeAttachedTo is the edge from an attachment to each object it is
	// attached to.
	EdgeAttachedTo = "attached_to"
	// EdgeAttachments is the inverse of [EdgeAttachedTo], read from the
	// object.
	EdgeAttachments = "attachments"
)

//go:embed schemas/attachment-1.json
var schema []byte

// Attachment is the data of an attachment object.
type Attachment struct {
	// URI locates the blob, such as "s3://bucket/key" or a store-relative
	// locator. The contract does not resolve it.
	URI string `json:"uri"`
	// MediaType is the blob's media type, lowercase, without parameters,
	// such as "image/png".
	MediaType string `json:"media_type"`
	// Size is the blob's length in bytes.
	Size int64 `json:"size"`
	// SHA256 is the lowercase hex SHA-256 of the blob.
	SHA256 string `json:"sha256"`
	// Name is a display or file name.
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

// Schema returns a copy of the JSON Schema of an attachment's data.
func Schema() []byte { return slices.Clone(schema) }

// Definition returns the attachment kind definition.
func Definition() objects.KindDef {
	return objects.KindDef{
		Name:    Name,
		Version: Version,
		Schema:  Schema(),
		Lifecycle: objects.Lifecycle{
			Mutability: objects.AppendOnly,
			Retention:  objects.RetentionKeep,
		},
		Index: objects.Index{
			Filter: []string{"media_type", "sha256"},
			Fulltext: []objects.FulltextField{
				{Field: "name", Weight: 1},
				{Field: "description", Weight: 0.5},
			},
		},
		Edges: []objects.EdgeSpec{{
			Name:        EdgeAttachedTo,
			Targets:     []string{objects.Wildcard},
			Cardinality: objects.Many,
			Inverse:     EdgeAttachments,
		}},
		Correlation: objects.CorrelationRule{
			Allowed: objects.CorrelationFields(),
		},
	}
}

// Kind ties [Attachment] to its definition.
var Kind = objects.MustKind[Attachment](Definition())

// Parse validates and decodes an attachment's JSON data strictly.
func Parse(data []byte) (Attachment, error) { return Kind.Parse(data) }

// Validate checks the attachment against its schema.
func (a Attachment) Validate() error { return Kind.Validate(a) }
