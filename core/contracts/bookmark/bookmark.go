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
// (once per distinct save id) and merges what the new save brings. Merge is
// order-independent: the same saves applied in any order give the same
// bookmark (every single value carries the stamp of the save that set it).
package bookmark

import (
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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
	// MaxTrimmedSaves bounds the digests of saves trimmed from Saves (16
	// bytes each in every revision): replays are recognized exactly for the
	// newest MaxSaves + MaxTrimmedSaves saves; past that, a save older than
	// every one kept is taken for a replay.
	MaxTrimmedSaves = 1000
	// Limits of the text fields (characters).
	MaxTitle       = 512
	MaxDescription = 4096
	MaxNote        = 16384
)

//go:embed schemas/bookmark-1.json
var schema []byte

// Bookmark is the data of a bookmark object.
type Bookmark struct {
	// TargetRef is what the bookmark points to (a ref, normalized).
	TargetRef string `json:"target_ref"`
	// Title is the target's title; empty when no save brought one (see
	// DisplayTitle).
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	// Summary is a summary of the target, written by whoever read it.
	Summary    string `json:"summary,omitempty"`
	Site       string `json:"site,omitempty"`
	ImageURL   string `json:"image_url,omitempty"`
	FaviconURL string `json:"favicon_url,omitempty"`
	// MediaType says what the target is ("article", "video", "repo", ...).
	MediaType string `json:"media_type,omitempty"`
	// SavedBy names the app or agent of the newest save that named one.
	SavedBy string `json:"saved_by,omitempty"`
	// SaveCount counts distinct saves (at least 1).
	SaveCount    int    `json:"save_count"`
	FirstSavedAt string `json:"first_saved_at,omitempty"`
	LastSavedAt  string `json:"last_saved_at,omitempty"`
	// Saves are the counted saves, oldest first, the newest MaxSaves kept.
	Saves []Save `json:"saves,omitempty"`
	// TrimmedSaves are digests (SaveDigest) of counted saves trimmed from
	// Saves, the newest MaxTrimmedSaves kept: a replay of one is not counted
	// again, and an older save (a backdated import) is still counted.
	TrimmedSaves []string `json:"trimmed_saves,omitempty"`
	// Note is the primary note: the newest one.
	Note string `json:"note,omitempty"`
	// Notes are every note with its time, oldest first, exact duplicates
	// merged into the newest copy, the newest MaxNotes kept.
	Notes       []Note              `json:"notes,omitempty"`
	Refs        []string            `json:"refs,omitempty"`
	Correlation objects.Correlation `json:"correlation,omitzero"`
	Provenance  *Provenance         `json:"provenance,omitempty"`
	// Stamps say which save set each single value (field name, or
	// "correlation.<id>", or "provenance"): Merge keeps the value of the
	// newest save, whatever the order the saves arrive in.
	Stamps map[string]Stamp `json:"stamps,omitempty"`
}

// Save is one counted save.
type Save struct {
	// ID identifies the save (the writer's id for it: a capture, a request).
	ID string `json:"id"`
	At string `json:"at"`
	By string `json:"by,omitempty"`
}

// Stamp is the save that set a value: its time and id.
type Stamp struct {
	At   string `json:"at"`
	Save string `json:"save"`
}

// Note is one note.
type Note struct {
	Text string `json:"text"`
	At   string `json:"at"`
	By   string `json:"by,omitempty"`
	// Save is the save that brought the note (ties on At break on it).
	Save string `json:"save,omitempty"`
}

// Provenance is where the newest save came from.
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
func Parse(data []byte) (Bookmark, error) {
	b, err := Kind.Parse(data)
	if err != nil {
		return Bookmark{}, err
	}
	return b, b.checkRefs()
}

// Validate checks the bookmark against its schema, and its refs with
// package ref.
func (b Bookmark) Validate() error {
	if err := Kind.Validate(b); err != nil {
		return err
	}
	return b.checkRefs()
}

func (b Bookmark) checkRefs() error {
	for i, s := range b.Saves {
		if strings.Contains(s.ID, MergedSuffix) {
			return fmt.Errorf("saves[%d].id: may not contain %q", i, MergedSuffix)
		}
	}
	if _, err := ref.Parse(b.TargetRef); err != nil {
		return fmt.Errorf("target_ref: %w", err)
	}
	for i, r := range b.Refs {
		if _, err := ref.Parse(r); err != nil {
			return fmt.Errorf("refs[%d]: %w", i, err)
		}
	}
	return nil
}

// DisplayTitle is the title to show: Title, else the target ref.
func (b Bookmark) DisplayTitle() string {
	if b.Title != "" {
		return b.Title
	}
	return b.TargetRef
}

// ID is the stable object id of the bookmark of target in namespace: a ULID
// (zero time, 80 bits of a SHA-256 of the kind, ref.NormalizationVersion, the
// namespace, the normalized target and seed, each length-prefixed). seed, when
// not empty, derives another id for the same target (a writer that recreates
// a bookmark deleted before). An invalid target is an error.
func ID(namespace string, target ref.Ref, seed string) (string, error) {
	n, err := ref.Normalize(string(target))
	if err != nil {
		return "", err
	}
	var in strings.Builder
	for _, f := range []string{Name, strconv.Itoa(ref.NormalizationVersion), namespace, string(n), seed} {
		in.WriteString(strconv.Itoa(len(f)) + ":" + f + "\n")
	}
	h := sha256.Sum256([]byte(in.String()))
	var b [16]byte
	copy(b[6:], h[:10])
	return ulid(b), nil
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
	// SaveID identifies the save (required): a save whose id was counted is
	// not counted again (a replay or a retry).
	SaveID string
	// At is when the save was made (required).
	At time.Time
	By string

	Title, Description, Summary, Site, ImageURL, FaviconURL, MediaType string
	Note                                                               string
	Refs                                                               []string
	Correlation                                                        objects.Correlation
	Provenance                                                         *Provenance
}

// SaveDigest is the digest TrimmedSaves keeps of a save id.
func SaveDigest(id string) string {
	h := sha256.Sum256([]byte(id))
	return fmt.Sprintf("%x", h[:8])
}

// Result says what Merge did.
type Result struct {
	// Counted is false when the save was counted before (its fields are still
	// applied: a later read of the same save may bring more), or when every
	// trimmed digest is used up and the save is older than every save kept
	// (it may have been counted and trimmed: nothing is applied).
	Counted bool
	// DescriptionChanged and SummaryChanged report a new, different, non-empty
	// value replacing an earlier non-empty one (a writer may merge the two),
	// with the earlier value.
	DescriptionChanged, SummaryChanged   bool
	PreviousDescription, PreviousSummary string
}

// MergedSuffix marks the stamp of a value a writer merged (SetMerged): the
// stamp of the newest save it took in, with this suffix on the save id. A
// merged value is replaced only by a save strictly newer in time than that
// stamp: the saves it took in (a rerun of one, a late enrichment) and saves
// of the same time never win it back. Save ids may not contain it.
const MergedSuffix = "+merged"

// MaxSaveID is the longest save id, in bytes: a stamp (at most 255) is a save
// id with MergedSuffix.
const MaxSaveID = 255 - len(MergedSuffix)

// SetMerged sets field ("description" or "summary") to a merged text written
// by the writer (two saves' texts merged into one). The field keeps the time
// of its current stamp and is stamped as merged, so only a save newer than
// the ones merged replaces it.
func (b *Bookmark) SetMerged(field, text string) error {
	var dst *string
	switch field {
	case "description":
		dst = &b.Description
	case "summary":
		dst = &b.Summary
	default:
		return fmt.Errorf("%w: %s is not a merged field", ErrSave, field)
	}
	text = cut(strings.TrimSpace(text), MaxDescription)
	if text == "" {
		return fmt.Errorf("%w: an empty merged text", ErrSave)
	}
	stamps := make(map[string]Stamp, len(b.Stamps)+1)
	for k, v := range b.Stamps {
		stamps[k] = v
	}
	cur := stamps[field]
	if !strings.HasSuffix(cur.Save, MergedSuffix) {
		cur.Save += MergedSuffix
	}
	if cur.At == "" {
		cur.At = b.LastSavedAt
	}
	stamps[field], b.Stamps, *dst = cur, stamps, text
	return nil
}

// ErrSave is wrapped by Merge's errors: the save cannot be applied.
var ErrSave = errors.New("bookmark: invalid save")

// Merge applies one save to b (the zero Bookmark for the first save) and
// returns the result. The save is counted once per distinct id; a save
// counted before still applies its fields (an enrichment of the same save).
// Every single
// value (title, description, summary, site, images, media type, saved_by,
// each correlation id, provenance) is the non-empty value of the newest save
// that brought one, newest by (At, SaveID), so the order saves arrive in does
// not matter. Notes are kept, each with its time, oldest first; an exact
// duplicate is merged into its newest copy, and the newest note is the
// primary one. Refs are a union of normalized refs. Text longer than the
// schema allows is cut.
func Merge(b Bookmark, in Incoming, target ref.Ref) (Bookmark, Result, error) {
	var res Result
	t, err := ref.Normalize(string(target))
	switch {
	case err != nil:
		return b, res, fmt.Errorf("%w: target: %v", ErrSave, err)
	case strings.TrimSpace(in.SaveID) == "":
		return b, res, fmt.Errorf("%w: a save id is required", ErrSave)
	case len(strings.TrimSpace(in.SaveID)) > MaxSaveID:
		return b, res, fmt.Errorf("%w: a save id longer than %d bytes", ErrSave, MaxSaveID)
	case strings.Contains(in.SaveID, MergedSuffix):
		return b, res, fmt.Errorf("%w: a save id may not contain %q", ErrSave, MergedSuffix)
	case in.At.IsZero():
		return b, res, fmt.Errorf("%w: a save time is required", ErrSave)
	case b.TargetRef != "" && b.TargetRef != string(t):
		return b, res, fmt.Errorf("%w: the bookmark points to %s, not %s", ErrSave, b.TargetRef, t)
	}
	refs := make([]string, 0, len(in.Refs))
	for _, r := range in.Refs {
		n, err := ref.Normalize(r)
		if err != nil {
			return b, res, fmt.Errorf("%w: refs: %v", ErrSave, err)
		}
		refs = append(refs, string(n))
	}
	at := in.At.UTC().Format(time.RFC3339Nano)
	st := Stamp{At: at, Save: strings.TrimSpace(in.SaveID)}
	known := slices.Contains(b.TrimmedSaves, SaveDigest(st.Save))
	for _, s := range b.Saves {
		if s.ID == st.Save {
			known = true
			st.At, at = s.At, s.At // the save's own time, as counted
		}
	}
	if !known && len(b.TrimmedSaves) >= MaxTrimmedSaves && len(b.Saves) >= MaxSaves &&
		!newer(st, Stamp{At: b.Saves[0].At, Save: b.Saves[0].ID}) {
		return b, res, nil
	}
	// Work on copies: b's slices and map are the caller's.
	b.Saves, b.Notes, b.Refs = slices.Clone(b.Saves), slices.Clone(b.Notes), slices.Clone(b.Refs)
	b.TrimmedSaves = slices.Clone(b.TrimmedSaves)
	stamps := make(map[string]Stamp, len(b.Stamps)+4)
	for k, v := range b.Stamps {
		stamps[k] = v
	}
	b.Stamps = stamps
	if b.Provenance != nil {
		p := *b.Provenance
		b.Provenance = &p
	}

	b.TargetRef = string(t)
	if !known {
		res.Counted = true
		b.SaveCount++
		b.Saves = append(b.Saves, Save{ID: st.Save, At: at, By: in.By})
		slices.SortStableFunc(b.Saves, func(x, y Save) int { return cmpStamp(Stamp{x.At, x.ID}, Stamp{y.At, y.ID}) })
		if n := len(b.Saves) - MaxSaves; n > 0 {
			for _, s := range b.Saves[:n] {
				b.TrimmedSaves = append(b.TrimmedSaves, SaveDigest(s.ID))
			}
			b.Saves = b.Saves[n:]
			// Sorted, so the document does not depend on arrival order; past the cap the
			// smallest digests go.
			slices.Sort(b.TrimmedSaves)
			if m := len(b.TrimmedSaves) - MaxTrimmedSaves; m > 0 {
				b.TrimmedSaves = b.TrimmedSaves[m:]
			}
		}
		if b.FirstSavedAt == "" || before(at, b.FirstSavedAt) {
			b.FirstSavedAt = at
		}
		if b.LastSavedAt == "" || before(b.LastSavedAt, at) {
			b.LastSavedAt = at
		}
	}
	// A value is replaced by a newer save, or again by the save that set it.
	wins := func(key string) (prevOther bool, ok bool) {
		cur, has := b.Stamps[key]
		if !has {
			return false, true
		}
		if strings.HasSuffix(cur.Save, MergedSuffix) {
			// A merged value: only a strictly newer save replaces it.
			return true, cmpTime(st.At, cur.At) > 0
		}
		if cur.Save == st.Save {
			return false, true // the save that set it, read again
		}
		return true, newer(st, cur)
	}

	// set applies v to the field key when the save wins it. It reports whether
	// it applied v, and whether that replaced a different value another save
	// had set.
	set := func(key string, dst *string, v string, max int) (applied, replaced bool) {
		v = cut(strings.TrimSpace(v), max)
		if v == "" {
			return false, false
		}
		other, ok := wins(key)
		if !ok {
			return false, false
		}
		replaced = other && *dst != "" && *dst != v
		b.Stamps[key] = st
		*dst = v
		return true, replaced
	}
	set("title", &b.Title, in.Title, MaxTitle)
	set("site", &b.Site, in.Site, 255)
	set("image_url", &b.ImageURL, webOnly(in.ImageURL), 2048)
	set("favicon_url", &b.FaviconURL, webOnly(in.FaviconURL), 2048)
	set("media_type", &b.MediaType, in.MediaType, 64)
	set("saved_by", &b.SavedBy, in.By, 255)
	prevD, prevS := b.Description, b.Summary
	if _, r := set("description", &b.Description, in.Description, MaxDescription); r {
		res.DescriptionChanged, res.PreviousDescription = true, prevD
	}
	if _, r := set("summary", &b.Summary, in.Summary, MaxDescription); r {
		res.SummaryChanged, res.PreviousSummary = true, prevS
	}
	for _, f := range objects.CorrelationFields() {
		v := b.Correlation.Get(f)
		if ok, _ := set("correlation."+string(f), &v, in.Correlation.Get(f), 255); ok {
			b.Correlation = setCorrelation(b.Correlation, f, v)
		}
	}
	if p := in.Provenance; p != nil && *p != (Provenance{}) {
		if _, ok := wins("provenance"); ok {
			c := *p
			c.PageURL = webOnly(c.PageURL)
			b.Provenance, b.Stamps["provenance"] = &c, st
		}
	}
	if n := cut(strings.TrimSpace(in.Note), MaxNote); n != "" {
		b.Notes = append(b.Notes, Note{Text: n, At: at, By: in.By, Save: st.Save})
		slices.SortStableFunc(b.Notes, func(x, y Note) int {
			if c := cmpTime(x.At, y.At); c != 0 {
				return c
			}
			if c := strings.Compare(x.Save, y.Save); c != 0 {
				return c
			}
			return strings.Compare(x.Text, y.Text)
		})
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
	// The union, sorted; past MaxRefs the first in order are kept (so the
	// result does not depend on the order saves arrive in).
	b.Refs = slices.Compact(slices.Sorted(slices.Values(append(b.Refs, refs...))))
	if len(b.Refs) > MaxRefs {
		b.Refs = b.Refs[:MaxRefs]
	}
	return b, res, nil
}

// webOnly is s when it is an http(s) ref (the schema's image, favicon and page
// URLs), else "": a bad URL is dropped, never failing the save.
func webOnly(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	r, err := ref.Parse(s)
	if err != nil || !r.IsWeb() || len(s) > 2048 {
		return ""
	}
	return s
}

// cut shortens s to at most n characters.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n]))
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func cmpTime(a, b string) int { return parseTime(a).Compare(parseTime(b)) }

func before(a, b string) bool { return cmpTime(a, b) < 0 }

// cmpStamp orders stamps by time, then save id.
func cmpStamp(a, b Stamp) int {
	if c := cmpTime(a.At, b.At); c != 0 {
		return c
	}
	return strings.Compare(a.Save, b.Save)
}

func newer(a, b Stamp) bool { return cmpStamp(a, b) > 0 }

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
