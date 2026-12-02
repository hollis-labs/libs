// Package tag is the tag kind, version 1: a named label that objects
// reference by ID from their envelope's tags. A tag is an object itself, so
// it can carry edges.
//
// The schema is embedded as schemas/tag-1.json. Tags are mutable, kept until
// deleted, filtered by slug and searched by name and description. A tag
// carries no correlation IDs: its namespace scopes it.
package tag

import (
	_ "embed"
	"slices"

	"github.com/hollis-labs/libs/core/contracts/objects"
)

const (
	// Name is the kind name.
	Name = "tag"
	// Version is the kind version this package defines.
	Version = 1
)

//go:embed schemas/tag-1.json
var schema []byte

// Tag is the data of a tag object.
type Tag struct {
	Name string `json:"name"`
	// Slug is lowercase letters and digits in hyphen-separated words.
	Slug        string `json:"slug"`
	Description string `json:"description,omitempty"`
	// Color is a palette token such as "zinc", or "#rrggbb".
	Color string `json:"color,omitempty"`
}

// Schema returns a copy of the JSON Schema of a tag's data.
func Schema() []byte { return slices.Clone(schema) }

// Definition returns the tag kind definition.
func Definition() objects.KindDef {
	return objects.KindDef{
		Name:    Name,
		Version: Version,
		Schema:  Schema(),
		Lifecycle: objects.Lifecycle{
			Mutability: objects.Mutable,
			Retention:  objects.RetentionKeep,
		},
		Index: objects.Index{
			Filter: []string{"slug"},
			Fulltext: []objects.FulltextField{
				{Field: "name", Weight: 1},
				{Field: "description", Weight: 0.5},
			},
		},
	}
}

// Kind ties [Tag] to its definition.
var Kind = objects.MustKind[Tag](Definition())

// Parse validates and decodes a tag's JSON data strictly.
func Parse(data []byte) (Tag, error) { return Kind.Parse(data) }

// Validate checks the tag against its schema.
func (t Tag) Validate() error { return Kind.Validate(t) }
