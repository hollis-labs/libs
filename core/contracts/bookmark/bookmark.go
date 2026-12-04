// Package bookmark is the bookmark kind, version 1: a pointer to a thing (a
// web page, a file, an object, a thing in another system) with what is known
// about it, the person's notes, and how often it was saved.
//
// The target is a ref (package ref). When it is an object in the same store,
// the bookmark also links it with the "points_to" edge; the target reads its
// bookmarks through the inverse, "bookmarked_by". Tags, collections, comments
// and attachments come through the generic edges, like any object.
//
// One live bookmark per target is the writer's rule, kept with ID (a stable
// object id derived from the namespace and the normalized target): saving the
// same target again updates the bookmark through Merge, which counts the save
// (once per distinct save id) and merges what the new save brings.
package bookmark

import (
	"crypto/sha256"
	_ "embed"
	"slices"
	"strings"
	"time"

	"github.com/hollis-labs/libs/core/contracts/objects"
	"github.com/hollis-labs/libs/core/contracts/ref"
)

const (
	// Name is the kind name.
	Name = "bookmark"
	// Version is the kind version.
	Version = 1
	// EdgePointsTo is the edge from a bookmark to the object it points to.
	EdgePointsTo = "points_to"
	// EdgeBookmarkedBy is the inverse of [EdgePointsTo], read from the target.
	EdgeBookmarkedBy = "bookmarked_by"
	// MaxSaves and MaxNotes bound the kept save and note history (oldest
	// dropped first); MaxRefs the related refs.
	MaxSaves = 200
	MaxNotes = 200
	MaxRefs  = 256
)

//go:embed schemas/bookmark-1.json
var schema []byte

// Bookmark is the data of a bookmark object.
type Bookmark struct {
	// TargetRef is what the bookmark points to (a ref, normalized).
	TargetRef   string `json:"target_ref"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	// Summary is a summary of the target, written by whoever read it.
	Summary    string `json:"summary,omitempty"`
	Site       string `json:"site,omitempty"`
	ImageURL   string `json:"image_url,omitempty"`
	FaviconURL string `json:"favicon_url,omitempty"`
	// MediaType says what the target is ("article", "video", "repo", ...).
	MediaType string `json:"media_type,omitempty"`
	// SavedBy names the app or agent of the latest save.
	SavedBy string `json:"saved_by,omitempty"`
	// SaveCount counts distinct saves (at least 1).
	SaveCount    int    `json:"save_count"`
	FirstSavedAt string `json:"first_saved_at,omitempty"`
	LastSavedAt  string `json:"last_saved_at,omitempty"`
	// Saves are the counted saves, oldest first, the last MaxSaves kept.
	Saves []Save `json:"saves,omitempty"`
	// Note is the primary note: the latest one.
	Note string `json:"note,omitempty"`
	// Notes are every note with its time, oldest first, exact duplicates
	// merged, the last MaxNotes kept.
	Notes       []Note              `json:"notes,omitempty"`
	Refs        []string            `json:"refs,omitempty"`
	Correlation objects.Correlation `json:"correlation,omitzero"`
	Provenance  *Provenance         `json:"provenance,omitempty"`
}

// Save is one counted save.
type Save struct {
	// ID identifies the save (the writer's id for it: a capture, a request).
	ID string `json:"id"`
	At string `json:"at"`
	By string `json:"by,omitempty"`
}

// Note is one note.
type Note struct {
	Text string `json:"text"`
	At   string `json:"at"`
	By   string `json:"by,omitempty"`
}

// Provenance is where the latest save came from.
type Provenance struct {
	SourceApp   string `json:"source_app,omitempty"`
	WindowTitle string `json:"window_title,omitempty"`
	PageURL     string `json:"page_url,omitempty"`
	// Origin is the writer's id of the record the save came from.
	Origin string `json:"origin,omitempty"`
}

// Schema returns a copy of the JSON Schema of a bookmark's data.
func Schema() []byte { return slices.Clone(schema) }

// Definition returns the bookmark kind definition.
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
			Filter: []string{"target_ref", "media_type", "saved_by", "save_count"},
			Fulltext: []objects.FulltextField{
				{Field: "title", Weight: 1},
				{Field: "description", Weight: 0.6},
				{Field: "summary", Weight: 0.5},
				{Field: "note", Weight: 0.6},
			},
			Embed: []string{"title", "description", "summary", "note"},
		},
		Edges: []objects.EdgeSpec{{
			Name:        EdgePointsTo,
			Targets:     []string{objects.Wildcard},
			Cardinality: objects.One,
			Inverse:     EdgeBookmarkedBy,
		}},
		Correlation: objects.CorrelationRule{
			Allowed: objects.CorrelationFields(),
		},
	}
}

// Kind ties [Bookmark] to its definition.
var Kind = objects.MustKind[Bookmark](Definition())

// Parse validates and decodes a bookmark's JSON data strictly.
func Parse(data []byte) (Bookmark, error) { return Kind.Parse(data) }

// Validate checks the bookmark against its schema.
func (b Bookmark) Validate() error { return Kind.Validate(b) }

// ID is the stable object id of the bookmark of target in namespace: a ULID
// (zero time, 80 bits of a SHA-256 of the namespace and the normalized
// target). seed, when not empty, derives another id for the same target (a
// writer that recreates a bookmark deleted before).
func ID(namespace string, target ref.Ref, seed string) string {
	h := sha256.Sum256([]byte("bookmark\n" + namespace + "\n" + string(target.Normalize()) + "\n" + seed))
	var b [16]byte
	copy(b[6:], h[:10])
	return ulid(b)
}

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

func ulid(b [16]byte) string {
	// 130 bits: two zero bits, then the 128, as 26 base32 digits.
	bit := func(i int) uint {
		if i < 2 {
			return 0
		}
		j := i - 2
		return uint(b[j/8]>>(7-uint(j%8))) & 1
	}
	var out [26]byte
	for k := range out {
		v := uint(0)
		for t := 0; t < 5; t++ {
			v = v<<1 | bit(k*5+t)
		}
		out[k] = crockford[v]
	}
	return string(out[:])
}

// Incoming is what one save brings.
type Incoming struct {
	// SaveID identifies the save; a save whose id is already in Saves is not
	// counted again (a replay or a retry).
	SaveID string
	At     time.Time
	By     string

	Title, Description, Summary, Site, ImageURL, FaviconURL, MediaType string
	Note                                                               string
	Refs                                                               []string
	Correlation                                                        objects.Correlation
	Provenance                                                         *Provenance
}

// Result says what Merge did.
type Result struct {
	// Counted is false when the save had been counted before.
	Counted bool
	// DescriptionChanged and SummaryChanged report a new, different, non-empty
	// value replacing an earlier non-empty one (a writer may merge the two),
	// with the earlier value.
	DescriptionChanged, SummaryChanged   bool
	PreviousDescription, PreviousSummary string
}

// Merge applies one save to b (the zero Bookmark for the first save) and
// returns the result. The save is counted once per distinct id. The newest
// save wins conflicts: single values (title, site, images, media type,
// saved_by, description, summary, provenance) take its non-empty values, and a
// conflicting correlation value is its value; empty fields are filled from any
// save. A save older than the latest one counted (one that arrives late) only
// fills empty fields. Notes are kept, each with its time, oldest first; an
// exact duplicate is merged into the latest copy, and the latest note is the
// primary one. Refs are a union. A save already counted changes nothing
// (Counted false).
func Merge(b Bookmark, in Incoming, target ref.Ref) (Bookmark, Result) {
	var res Result
	at := in.At.UTC().Format(time.RFC3339Nano)
	if in.SaveID != "" {
		for _, s := range b.Saves {
			if s.ID == in.SaveID {
				return b, res
			}
		}
	}
	res.Counted = true
	newest := b.LastSavedAt == "" || !in.At.Before(parseTime(b.LastSavedAt))
	b.TargetRef = string(target.Normalize())
	b.SaveCount++
	if b.FirstSavedAt == "" || in.At.Before(parseTime(b.FirstSavedAt)) {
		b.FirstSavedAt = at
	}
	if newest {
		b.LastSavedAt = at
	}
	if in.SaveID != "" {
		b.Saves = append(b.Saves, Save{ID: in.SaveID, At: at, By: in.By})
		sortByTime(b.Saves, func(s Save) string { return s.At })
		if len(b.Saves) > MaxSaves {
			b.Saves = b.Saves[len(b.Saves)-MaxSaves:]
		}
	}
	single := func(dst *string, v string) {
		if v = strings.TrimSpace(v); v != "" && (newest || *dst == "") {
			*dst = v
		}
	}
	single(&b.Title, in.Title)
	single(&b.Site, in.Site)
	single(&b.ImageURL, in.ImageURL)
	single(&b.FaviconURL, in.FaviconURL)
	single(&b.MediaType, in.MediaType)
	single(&b.SavedBy, in.By)
	changed := func(dst *string, v string, flag *bool, prev *string) {
		v = strings.TrimSpace(v)
		if v == "" || v == *dst || (!newest && *dst != "") {
			return
		}
		if *dst != "" {
			*flag, *prev = true, *dst
		}
		*dst = v
	}
	changed(&b.Description, in.Description, &res.DescriptionChanged, &res.PreviousDescription)
	changed(&b.Summary, in.Summary, &res.SummaryChanged, &res.PreviousSummary)
	if n := strings.TrimSpace(in.Note); n != "" {
		b.Notes = append(b.Notes, Note{Text: n, At: at, By: in.By})
		sortByTime(b.Notes, func(x Note) string { return x.At })
		// Keep the latest copy of each text.
		seen := map[string]bool{}
		kept := make([]Note, 0, len(b.Notes))
		for i := len(b.Notes) - 1; i >= 0; i-- {
			if x := b.Notes[i]; !seen[x.Text] {
				seen[x.Text] = true
				kept = append(kept, x)
			}
		}
		slices.Reverse(kept)
		if len(kept) > MaxNotes {
			kept = kept[len(kept)-MaxNotes:]
		}
		b.Notes = kept
	}
	if len(b.Notes) > 0 {
		b.Note = b.Notes[len(b.Notes)-1].Text
	}
	for _, r := range in.Refs {
		if r = strings.TrimSpace(r); r != "" && !slices.Contains(b.Refs, r) && len(b.Refs) < MaxRefs {
			b.Refs = append(b.Refs, r)
		}
	}
	for _, f := range objects.CorrelationFields() {
		if v := in.Correlation.Get(f); v != "" && (newest || b.Correlation.Get(f) == "") {
			b.Correlation = setCorrelation(b.Correlation, f, v)
		}
	}
	if in.Provenance != nil && *in.Provenance != (Provenance{}) && (newest || b.Provenance == nil) {
		p := *in.Provenance
		b.Provenance = &p
	}
	if b.Title == "" {
		b.Title = b.TargetRef
	}
	return b, res
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// sortByTime orders xs by their time, oldest first, keeping the order of
// equal times.
func sortByTime[T any](xs []T, at func(T) string) {
	slices.SortStableFunc(xs, func(a, b T) int { return parseTime(at(a)).Compare(parseTime(at(b))) })
}

func setCorrelation(c objects.Correlation, f objects.CorrelationField, v string) objects.Correlation {
	switch f {
	case objects.CorrelationProject:
		c.Project = v
	case objects.CorrelationTask:
		c.Task = v
	case objects.CorrelationSession:
		c.Session = v
	case objects.CorrelationAgent:
		c.Agent = v
	case objects.CorrelationRun:
		c.Run = v
	case objects.CorrelationTrace:
		c.Trace = v
	case objects.CorrelationWorkstream:
		c.Workstream = v
	}
	return c
}
