// Package inbox is the inbox-item kind, version 1: something waiting for a
// person or an agent to review it. An item points at what is under review
// through its "subject" edge, to any kind; the subject reads its inbox items
// through the inverse, "inbox_items". An item with no subject edge stands on
// its own (its title and summary say what to decide).
//
// The schema is embedded as schemas/inbox-item-1.json. Inbox items are
// revisioned, so every status change is kept; they are kept until deleted,
// filtered by status and reviewer, and searched by title, summary and note.
//
// # Status
//
// An item starts [New]. A reviewer accepts or rejects it, which records the
// reviewer and the decision time (the schema requires both for those
// statuses), and may change the decision later. Any item can be archived;
// [Archived] is final. [CanTransition] encodes this; the schema checks one
// state at a time, so a store or service applies the transition rule.
package inbox

import (
	_ "embed"
	"slices"
	"time"

	"github.com/hollis-labs/libs/core/contracts/objects"
)

const (
	// Name is the kind name.
	Name = "inbox-item"
	// Version is the kind version this package defines.
	Version = 1
	// EdgeSubject is the edge from an inbox item to what it is about.
	EdgeSubject = "subject"
	// EdgeInboxItems is the inverse of [EdgeSubject], read from the subject.
	EdgeInboxItems = "inbox_items"
)

//go:embed schemas/inbox-item-1.json
var schema []byte

// Status is the review state of an inbox item.
type Status string

const (
	New      Status = "new"
	Accepted Status = "accepted"
	Rejected Status = "rejected"
	Archived Status = "archived"
)

// Decided reports whether s records a review decision.
func (s Status) Decided() bool { return s == Accepted || s == Rejected }

// CanTransition reports whether an item may move from one status to another:
// new to any other status, accepted and rejected to each other or to
// archived, and nothing out of archived. Staying in a status is allowed
// except for archived, whose data does not change.
func CanTransition(from, to Status) bool {
	switch from {
	case New:
		return slices.Contains([]Status{New, Accepted, Rejected, Archived}, to)
	case Accepted, Rejected:
		return to == Accepted || to == Rejected || to == Archived
	}
	return false
}

// Item is the data of an inbox-item object.
type Item struct {
	Title   string `json:"title"`
	Summary string `json:"summary,omitempty"`
	Status  Status `json:"status"`
	// Reasons say why the item needs review, as short codes such as
	// "low-confidence" or "new-source".
	Reasons []string `json:"reasons,omitempty"`
	// Reviewer is the principal that made the decision. Required when
	// Status is accepted or rejected.
	Reviewer string `json:"reviewer,omitempty"`
	// Note is the reviewer's reason for the decision.
	Note string `json:"note,omitempty"`
	// DecidedAt is when the decision was made. Required when Status is
	// accepted or rejected.
	DecidedAt *time.Time `json:"decided_at,omitempty"`
}

// Decide returns the item with a decision recorded: status, reviewer, note
// and time. It does not check the transition; see [CanTransition].
func (it Item) Decide(status Status, reviewer, note string, at time.Time) Item {
	at = at.UTC()
	it.Status, it.Reviewer, it.Note, it.DecidedAt = status, reviewer, note, &at
	return it
}

// Schema returns a copy of the JSON Schema of an inbox item's data.
func Schema() []byte { return slices.Clone(schema) }

// Definition returns the inbox-item kind definition.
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
			Filter: []string{"status", "reviewer"},
			Fulltext: []objects.FulltextField{
				{Field: "title", Weight: 1},
				{Field: "summary", Weight: 0.6},
				{Field: "note", Weight: 0.3},
			},
		},
		Edges: []objects.EdgeSpec{{
			Name:        EdgeSubject,
			Targets:     []string{objects.Wildcard},
			Cardinality: objects.One,
			Inverse:     EdgeInboxItems,
		}},
		Correlation: objects.CorrelationRule{
			Allowed: objects.CorrelationFields(),
		},
	}
}

// Kind ties [Item] to its definition.
var Kind = objects.MustKind[Item](Definition())

// Parse validates and decodes an inbox item's JSON data strictly.
func Parse(data []byte) (Item, error) { return Kind.Parse(data) }

// Validate checks the item against its schema.
func (it Item) Validate() error { return Kind.Validate(it) }
