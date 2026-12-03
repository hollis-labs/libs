// Package comment is the comment kind, version 2: a text comment on any
// object. A comment points at its subject through its "on" edge; the
// subject reads its comments through the inverse, "comments".
//
// The schema is embedded as schemas/comment-1.json. Comments are revisioned,
// kept until deleted, searched by body, and the body is embedded for vector
// search. Version 2 differs from version 1 only in that index.embed; both
// share the data schema and lifecycle, so an object moves between them
// freely. The author is the object's
// meta.created_by.
package comment

import (
	_ "embed"
	"slices"

	"github.com/hollis-labs/libs/core/contracts/objects"
)

const (
	// Name is the kind name.
	Name = "comment"
	// Version is the current kind version: version 1 with the body marked
	// for embedding (index.embed). The data schema is the same.
	Version = 2
	// VersionV1 is the first version, still registered for the objects
	// written with it.
	VersionV1 = 1
	// EdgeOn is the edge from a comment to its subject.
	EdgeOn = "on"
	// EdgeComments is the inverse of [EdgeOn], read from the subject.
	EdgeComments = "comments"
)

//go:embed schemas/comment-1.json
var schema []byte

// Format is the markup of a comment body.
type Format string

const (
	// Markdown is the format when none is set.
	Markdown  Format = "markdown"
	PlainText Format = "plain_text"
)

// Comment is the data of a comment object.
type Comment struct {
	Body string `json:"body"`
	// Format is empty for [Markdown].
	Format Format `json:"format,omitempty"`
}

// Schema returns a copy of the JSON Schema of a comment's data.
func Schema() []byte { return slices.Clone(schema) }

// Definition returns the current comment kind definition ([Version]):
// [DefinitionV1] with the body in index.embed.
func Definition() objects.KindDef {
	d := DefinitionV1()
	d.Version = Version
	d.Index.Embed = []string{"body"}
	return d
}

// DefinitionV1 returns the comment kind definition, version 1.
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
			Fulltext: []objects.FulltextField{{Field: "body", Weight: 1}},
		},
		Edges: []objects.EdgeSpec{{
			Name:        EdgeOn,
			Targets:     []string{objects.Wildcard},
			Cardinality: objects.One,
			Inverse:     EdgeComments,
		}},
		Correlation: objects.CorrelationRule{
			Allowed: objects.CorrelationFields(),
		},
	}
}

// Kind ties [Comment] to its current definition.
var Kind = objects.MustKind[Comment](Definition())

// KindV1 ties [Comment] to version 1. Its data reads as version 2 data.
var KindV1 = objects.MustKind[Comment](DefinitionV1())

// Parse validates and decodes a comment's JSON data strictly.
func Parse(data []byte) (Comment, error) { return Kind.Parse(data) }

// Validate checks the comment against its schema.
func (c Comment) Validate() error { return Kind.Validate(c) }
