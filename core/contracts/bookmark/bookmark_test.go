package bookmark_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hollis-labs/libs/core/contracts/bookmark"
	"github.com/hollis-labs/libs/core/contracts/objects"
	"github.com/hollis-labs/libs/core/contracts/ref"
)

// The bookmark/1 definition hash. A published version never changes, so a
// change here needs a new Version.
const wantHash = "e60d984f26154118f8ead4f5e73ae8ae757764e246d2fec47a5156c49704b7a0"

func TestDefinitionHash(t *testing.T) {
	if got := bookmark.Kind.Hash(); got != wantHash {
		t.Fatalf("bookmark/1 hash = %s, want %s", got, wantHash)
	}
}

func TestDefinition(t *testing.T) {
	c := bookmark.Kind.Compiled()
	d := c.Def()
	if d.Lifecycle.Mutability != objects.Revisioned || len(d.Index.Embed) != 4 {
		t.Fatalf("definition %+v", d)
	}
	e, ok := c.Edge(bookmark.EdgePointsTo)
	if !ok || e.Cardinality != objects.One || e.Inverse != bookmark.EdgeBookmarkedBy || !e.AllowsTarget("document") {
		t.Fatalf("points_to %+v", e)
	}
}

func TestValidate(t *testing.T) {
	good := bookmark.Bookmark{TargetRef: "https://example.com/post", Title: "Post", SaveCount: 1, ImageURL: "https://example.com/i.png",
		Notes: []bookmark.Note{{Text: "why", At: "2026-12-04T10:00:00Z"}}, Refs: []string{"tracker.task:T-1"},
		Stamps: map[string]bookmark.Stamp{"title": {At: "2026-12-04T10:00:00Z", Save: "s1"}}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(good)
	if out, err := bookmark.Parse(raw); err != nil || out.Title != "Post" {
		t.Fatalf("round trip: %v", err)
	}
	if err := (bookmark.Bookmark{TargetRef: "tracker.task:T-9", SaveCount: 1}).Validate(); err != nil {
		t.Fatalf("no title: %v", err)
	}
	for name, bad := range map[string]bookmark.Bookmark{
		"no target":    {Title: "t", SaveCount: 1},
		"bad target":   {TargetRef: "not a ref", Title: "t", SaveCount: 1},
		"credentials":  {TargetRef: "https://u:p@example.com/", SaveCount: 1},
		"javascript":   {TargetRef: "javascript:alert(1)", SaveCount: 1},
		"control":      {TargetRef: "https://example.com/\x01", SaveCount: 1},
		"js image":     {TargetRef: "https://example.com", SaveCount: 1, ImageURL: "javascript:alert(1)"},
		"cred favicon": {TargetRef: "https://example.com", SaveCount: 1, FaviconURL: "https://u@example.com/f.ico"},
		"data page":    {TargetRef: "https://example.com", SaveCount: 1, Provenance: &bookmark.Provenance{PageURL: "data:text/html,x"}},
		"zero saves":   {TargetRef: "https://example.com", Title: "t"},
		"media type":   {TargetRef: "https://example.com", Title: "t", SaveCount: 1, MediaType: "Article!"},
		"bad ref":      {TargetRef: "https://example.com", Title: "t", SaveCount: 1, Refs: []string{"x y"}},
		"long note":    {TargetRef: "https://example.com", Title: "t", SaveCount: 1, Note: strings.Repeat("n", 16385)},
		"bad stamp":    {TargetRef: "https://example.com", SaveCount: 1, Stamps: map[string]bookmark.Stamp{"note": {At: "2026-12-04T10:00:00Z", Save: "s"}}},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if (bookmark.Bookmark{TargetRef: "tracker.task:T-9"}).DisplayTitle() != "tracker.task:T-9" {
		t.Fatal("DisplayTitle")
	}
}

func TestID(t *testing.T) {
	id := func(ns, target, seed string) string {
		t.Helper()
		s, err := bookmark.ID(ns, ref.Ref(target), seed)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	a := id("user/a/bookmarks", "https://Example.com/post?utm_source=x", "")
	b := id("user/a/bookmarks", "  https://example.com/post#top", "")
	if a != b || !regexp.MustCompile(`^[0-7][0-9A-HJKMNP-TV-Z]{25}$`).MatchString(a) {
		t.Fatalf("ids %s %s", a, b)
	}
	if id("user/b/bookmarks", "https://example.com/post", "") == a || id("user/a/bookmarks", "https://example.com/post", a) == a {
		t.Fatal("namespace and seed must change the id")
	}
	// Length-prefixed fields: moving a boundary changes the id.
	if id("user/a", "x.y:bc", "") == id("user/a", "x.y:b", "c") {
		t.Fatal("field boundaries are ambiguous")
	}
	if _, err := bookmark.ID("user/a", "not a ref", ""); err == nil {
		t.Fatal("an invalid target got an id")
	}
}

var t0 = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

func merge(t *testing.T, b bookmark.Bookmark, in bookmark.Incoming) (bookmark.Bookmark, bookmark.Result) {
	t.Helper()
	out, res, err := bookmark.Merge(b, in, "https://example.com/post")
	if err != nil {
		t.Fatal(err)
	}
	if err := out.Validate(); err != nil {
		t.Fatalf("merged bookmark invalid: %v", err)
	}
	return out, res
}

func TestMerge(t *testing.T) {
	b, r := merge(t, bookmark.Bookmark{}, bookmark.Incoming{SaveID: "s1", At: t0, By: "app", Title: "Post",
		Description: "First description", Note: "first note", Refs: []string{"Tracker.Task:T-1"},
		Correlation: objects.Correlation{Project: "p1", Task: "t1"}})
	if !r.Counted || b.SaveCount != 1 || b.FirstSavedAt != b.LastSavedAt || b.Note != "first note" || b.Title != "Post" || b.Refs[0] != "tracker.task:T-1" {
		t.Fatalf("first save: %+v %+v", b, r)
	}
	// A replay of the same save: not counted; its fields stay.
	again, r := merge(t, b, bookmark.Incoming{SaveID: "s1", At: t0.Add(time.Hour), Title: "Post"})
	if r.Counted || again.SaveCount != 1 || again.Title != "Post" || again.LastSavedAt != b.LastSavedAt {
		t.Fatalf("replay counted: %+v", again)
	}
	// The same save read again with more (an enrichment): not counted, applied.
	again, r = merge(t, b, bookmark.Incoming{SaveID: "s1", At: t0, Summary: "A summary", Title: "Post, fetched"})
	if r.Counted || again.SaveCount != 1 || again.Summary != "A summary" || again.Title != "Post, fetched" || r.SummaryChanged {
		t.Fatalf("enrichment: %+v %+v", again, r)
	}
	// A distinct save: counted, merged.
	b, r = merge(t, b, bookmark.Incoming{SaveID: "s2", At: t0.Add(2 * time.Hour), By: "agent",
		Description: "Second description", Note: "second note", Refs: []string{"tracker.task:T-1", "git:o/r"},
		Correlation: objects.Correlation{Task: "t2", Agent: "a1"}, ImageURL: "https://example.com/i.png"})
	if !r.Counted || b.SaveCount != 2 || b.Title != "Post" || b.SavedBy != "agent" || b.Note != "second note" || len(b.Notes) != 2 {
		t.Fatalf("second save: %+v", b)
	}
	if !r.DescriptionChanged || r.PreviousDescription != "First description" || b.Description != "Second description" {
		t.Fatalf("description: %+v / %q", r, b.Description)
	}
	if b.Correlation != (objects.Correlation{Project: "p1", Task: "t2", Agent: "a1"}) || len(b.Refs) != 2 {
		t.Fatalf("correlation %+v refs %v", b.Correlation, b.Refs)
	}
	// The first note again: merged into the newest copy.
	b, _ = merge(t, b, bookmark.Incoming{SaveID: "s3", At: t0.Add(3 * time.Hour), Note: "first note"})
	if len(b.Notes) != 2 || b.Note != "first note" || b.Notes[1].Text != "first note" || b.SaveCount != 3 {
		t.Fatalf("duplicate note: %+v", b.Notes)
	}
	// No title: none stored; the target shows.
	nt, _, _ := bookmark.Merge(bookmark.Bookmark{}, bookmark.Incoming{SaveID: "x", At: t0}, "tracker.task:T-9")
	if nt.Title != "" || nt.DisplayTitle() != "tracker.task:T-9" {
		t.Fatalf("title %q", nt.Title)
	}
	// A long target with no title is still valid, and a real title replaces nothing stored.
	long := "https://example.com/" + strings.Repeat("p", 1000)
	lb, _, err := bookmark.Merge(bookmark.Bookmark{}, bookmark.Incoming{SaveID: "l", At: t0}, ref.Ref(long))
	if err != nil || lb.Validate() != nil {
		t.Fatalf("long target: %v %v", err, lb.Validate())
	}
	lb, _, _ = bookmark.Merge(lb, bookmark.Incoming{SaveID: "l2", At: t0.Add(-time.Hour), Title: "Real"}, ref.Ref(long))
	if lb.Title != "Real" {
		t.Fatalf("a real title after the fallback: %q", lb.Title)
	}
}

func TestMergeRefusals(t *testing.T) {
	ok := bookmark.Incoming{SaveID: "s", At: t0}
	for name, c := range map[string]struct {
		b      bookmark.Bookmark
		in     bookmark.Incoming
		target ref.Ref
	}{
		"no save id":  {in: bookmark.Incoming{At: t0}, target: "https://example.com"},
		"blank id":    {in: bookmark.Incoming{SaveID: "  ", At: t0}, target: "https://example.com"},
		"zero time":   {in: bookmark.Incoming{SaveID: "s"}, target: "https://example.com"},
		"bad target":  {in: ok, target: "not a ref"},
		"mismatch":    {b: bookmark.Bookmark{TargetRef: "https://example.com/a", SaveCount: 1}, in: ok, target: "https://example.com/b"},
		"bad rel ref": {in: bookmark.Incoming{SaveID: "s", At: t0, Refs: []string{"x y"}}, target: "https://example.com"},
	} {
		if _, _, err := bookmark.Merge(c.b, c.in, c.target); !errors.Is(err, bookmark.ErrSave) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Too-long text is cut to the schema's limits.
	b, _, err := bookmark.Merge(bookmark.Bookmark{}, bookmark.Incoming{SaveID: "s", At: t0, Description: strings.Repeat("d", 5000),
		Note: strings.Repeat("n", 20000), Title: strings.Repeat("t", 600)}, "https://example.com")
	if err != nil || b.Validate() != nil || len([]rune(b.Description)) != bookmark.MaxDescription || len([]rune(b.Note)) != bookmark.MaxNote {
		t.Fatalf("limits: %v %v", err, b.Validate())
	}
}

// The same saves in any order give the same bookmark; equal times break on the save id.
func TestMergeOrderIndependent(t *testing.T) {
	saves := []bookmark.Incoming{
		{SaveID: "a", At: t0, Description: "one", Title: "T1", Correlation: objects.Correlation{Task: "x"}, Note: "n1",
			Provenance: &bookmark.Provenance{SourceApp: "a"}},
		{SaveID: "b", At: t0.Add(time.Hour), Description: "two", Correlation: objects.Correlation{Project: "p"}, Note: "n2", Refs: []string{"git:z"}},
		{SaveID: "c", At: t0.Add(2 * time.Hour), Title: "T3", Refs: []string{"git:a"}, Provenance: &bookmark.Provenance{SourceApp: "c"}},
		{SaveID: "d", At: t0.Add(time.Hour), Description: "tie", Site: "S"}, // the same time as b: d > b by id
	}
	orders := [][]int{{0, 1, 2, 3}, {2, 0, 1, 3}, {3, 2, 1, 0}, {1, 3, 0, 2}, {2, 3, 0, 1}}
	var first bookmark.Bookmark
	for i, o := range orders {
		var b bookmark.Bookmark
		for _, k := range o {
			b, _ = merge(t, b, saves[k])
		}
		if b.Description != "tie" || b.Title != "T3" || b.Correlation.Task != "x" || b.Note != "n2" || b.Provenance.SourceApp != "c" ||
			b.FirstSavedAt != t0.Format(time.RFC3339Nano) || b.SaveCount != 4 {
			t.Fatalf("order %v: %+v", o, b)
		}
		if i == 0 {
			first = b
		} else if !reflect.DeepEqual(first, b) {
			t.Fatalf("order %v differs:\n%+v\n%+v", o, first, b)
		}
	}
}

// Replays stay idempotent past MaxSaves, and a backdated save is still counted.
func TestMergeLongHistory(t *testing.T) {
	var b bookmark.Bookmark
	for i := range 250 {
		b, _ = merge(t, b, bookmark.Incoming{SaveID: fmt.Sprintf("s%03d", i), At: t0.Add(time.Duration(i) * time.Minute)})
	}
	if b.SaveCount != 250 || len(b.Saves) != bookmark.MaxSaves || len(b.TrimmedSaves) != 50 {
		t.Fatalf("history: %d saves kept, %d trimmed", len(b.Saves), len(b.TrimmedSaves))
	}
	for _, replay := range []string{"s000", "s049", "s050", "s249"} {
		if _, r := merge(t, b, bookmark.Incoming{SaveID: replay, At: t0}); r.Counted {
			t.Fatalf("replay of %s counted", replay)
		}
	}
	old, r := merge(t, b, bookmark.Incoming{SaveID: "import-1", At: t0.Add(-24 * time.Hour)})
	if !r.Counted || old.SaveCount != 251 || old.FirstSavedAt != t0.Add(-24*time.Hour).Format(time.RFC3339Nano) {
		t.Fatalf("a backdated save: %+v %d", r, old.SaveCount)
	}
	if _, r := merge(t, old, bookmark.Incoming{SaveID: "import-1", At: t0.Add(-24 * time.Hour)}); r.Counted {
		t.Fatal("a backdated save counted twice")
	}
}
