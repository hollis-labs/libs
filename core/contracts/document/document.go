// Package document is the document kind, version 2: a finished piece of
// writing (a report, a decision record, a procedure, an investigation) kept
// as text. A newer document replaces an older one through its "supersedes"
// edge; the older reads its replacement through the inverse,
// "superseded_by". Edits that keep the same document are revisions of it.
//
// The schema is embedded as schemas/document-1.json. Documents are
// revisioned, kept until deleted, filtered by doc_type and source,
// searched by title, summary and body, and the body is embedded for vector
// search. Version 2 differs from version 1 only in that index.embed; both
// share the data schema and lifecycle, so an object moves between them
// freely. The author is the object's
// meta.created_by.
//
// Producer-specific fields (frontmatter, routing, delivery) do not belong in
// the data: a producer adds them through a child kind.
package document

import (
	_ "embed"
	"slices"

	"github.com/hollis-labs/libs/core/contracts/objects"
)

const (
	// Name is the kind name.
	Name = "document"
	// Version is the current kind version: version 1 with the body marked
	// for embedding (index.embed). The data schema is the same.
	Version = 2
	// VersionV1 is the first version, still registered for the objects
	// written with it.
	VersionV1 = 1
	// EdgeSupersedes is the edge from a document to the one it replaces.
	EdgeSupersedes = "supersedes"
	// EdgeSupersededBy is the inverse of [EdgeSupersedes], read from the
	// replaced document.
	EdgeSupersededBy = "superseded_by"
)

//go:embed schemas/document-1.json
var schema []byte

// Format is the markup of a document body.
type Format string

const (
	// Markdown is the format when none is set.
	Markdown  Format = "markdown"
	PlainText Format = "plain_text"
)

// Document is the data of a document object.
type Document struct {
	Title   string `json:"title"`
	Summary string `json:"summary,omitempty"`
	Body    string `json:"body"`
	// Format is empty for [Markdown].
	Format Format `json:"format,omitempty"`
	// DocType says what the document is, such as "report" or "adr":
	// lowercase letters, digits, '.', '_' and '-'. Empty is a plain document.
	DocType string `json:"doc_type,omitempty"`
	// Source names the producer, with the DocType alphabet.
	Source string `json:"source,omitempty"`
	// SourceURI is where the producer read the content from. It is
	// recorded, never fetched.
	SourceURI string `json:"source_uri,omitempty"`
}

// Schema returns a copy of the JSON Schema of a document's data.
func Schema() []byte { return slices.Clone(schema) }

// Definition returns the current document kind definition ([Version]):
// [DefinitionV1] with the body in index.embed.
func Definition() objects.KindDef {
	d := DefinitionV1()
	d.Version = Version
	d.Index.Embed = []string{"body"}
	return d
}

// DefinitionV1 returns the document kind definition, version 1.
func DefinitionV1() objects.KindDef {
	return objects.KindDef{
		Name:    Name,
		Version: VersionV1,
		Schema:  Schema(),
		Lifecycle: objects.Lifecycle{
			Mutability: objects.Revisioned,
			Retention:  objects.RetentionKeep,
		},
		Index: objects.Index{
			Filter: []string{"doc_type", "source"},
			Fulltext: []objects.FulltextField{
				{Field: "title", Weight: 1},
				{Field: "summary", Weight: 0.6},
				{Field: "body", Weight: 0.4},
			},
		},
		Edges: []objects.EdgeSpec{{
			Name:        EdgeSupersedes,
			Targets:     []string{Name},
			Cardinality: objects.One,
			Inverse:     EdgeSupersededBy,
		}},
		Correlation: objects.CorrelationRule{
			Allowed: objects.CorrelationFields(),
		},
	}
}

// Kind ties [Document] to its current definition.
var Kind = objects.MustKind[Document](Definition())

// KindV1 ties [Document] to version 1. Its data reads as version 2 data.
var KindV1 = objects.MustKind[Document](DefinitionV1())

// Parse validates and decodes a document's JSON data strictly.
func Parse(data []byte) (Document, error) { return Kind.Parse(data) }

// Validate checks the document against its schema.
func (d Document) Validate() error { return Kind.Validate(d) }
