// Package comment is the comment kind, version 1: a text comment on any
// object. A comment points at its subject through its "on" edge; the
// subject reads its comments through the inverse, "comments".
//
// The schema is embedded as schemas/comment-1.json. Comments are revisioned,
// kept until deleted and searched by body. The author is the object's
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
	// Version is the kind version this package defines.
	Version = 1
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

// Definition returns the comment kind definition.
func Definition() objects.KindDef {
	return objects.KindDef{
		Name:    Name,
		Version: Version,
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

// Kind ties [Comment] to its definition.
var Kind = objects.MustKind[Comment](Definition())

// Parse validates and decodes a comment's JSON data strictly.
func Parse(data []byte) (Comment, error) { return Kind.Parse(data) }

// Validate checks the comment against its schema.
func (c Comment) Validate() error { return Kind.Validate(c) }
