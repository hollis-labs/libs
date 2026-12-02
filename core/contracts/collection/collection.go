// Package collection is the collection kind, version 1: a named, ordered
// set of objects of any kind. A collection holds its members through its
// ordered "contains" edge; a member reads the collections it is in through
// the inverse, "collections". An object may be in many collections.
//
// The schema is embedded as schemas/collection-1.json and the contains edge
// data schema as schemas/contains-1.json: an optional note on why the member
// is there. Collections are mutable, kept until deleted, filtered by slug
// and searched by name and description.
package collection

import (
	_ "embed"
	"slices"

	"github.com/hollis-labs/libs/core/contracts/objects"
)

const (
	// Name is the kind name.
	Name = "collection"
	// Version is the kind version this package defines.
	Version = 1
	// EdgeContains is the ordered edge from a collection to each member.
	EdgeContains = "contains"
	// EdgeCollections is the inverse of [EdgeContains], read from a member.
	EdgeCollections = "collections"
)

var (
	//go:embed schemas/collection-1.json
	schema []byte
	//go:embed schemas/contains-1.json
	containsSchema []byte
)

// Collection is the data of a collection object.
type Collection struct {
	Name string `json:"name"`
	// Slug is lowercase letters and digits in hyphen-separated words.
	Slug        string `json:"slug,omitempty"`
	Description string `json:"description,omitempty"`
}

// Contains is the data of a contains edge. It is optional: an edge with no
// data is valid.
type Contains struct {
	Note string `json:"note,omitempty"`
}

// Schema returns a copy of the JSON Schema of a collection's data.
func Schema() []byte { return slices.Clone(schema) }

// ContainsSchema returns a copy of the JSON Schema of a contains edge's data.
func ContainsSchema() []byte { return slices.Clone(containsSchema) }

// Definition returns the collection kind definition.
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
		Edges: []objects.EdgeSpec{{
			Name:        EdgeContains,
			Targets:     []string{objects.Wildcard},
			Cardinality: objects.Many,
			Inverse:     EdgeCollections,
			Ordered:     true,
			Schema:      ContainsSchema(),
		}},
		Correlation: objects.CorrelationRule{
			Allowed: objects.CorrelationFields(),
		},
	}
}

// Kind ties [Collection] to its definition.
var Kind = objects.MustKind[Collection](Definition())

// Parse validates and decodes a collection's JSON data strictly.
func Parse(data []byte) (Collection, error) { return Kind.Parse(data) }

// Validate checks the collection against its schema.
func (c Collection) Validate() error { return Kind.Validate(c) }

// ValidateContains checks contains edge data against its schema.
func ValidateContains(data []byte) error {
	return Kind.Compiled().ValidateEdgeData(EdgeContains, data)
}
