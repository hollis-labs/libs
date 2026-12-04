package bookmark_test

import (
	"encoding/json"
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
const wantHash = "5eb507adffe891fac51657f188000a2048f12fa39e1cdab951298277f859298d"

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
	good := bookmark.Bookmark{TargetRef: "https://example.com/post", Title: "Post", SaveCount: 1,
		Notes: []bookmark.Note{{Text: "why", At: "2026-12-04T10:00:00Z"}}, Refs: []string{"tracker.task:T-1"}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(good)
	if out, err := bookmark.Parse(raw); err != nil || out.Title != "Post" {
		t.Fatalf("round trip: %v", err)
	}
	for name, bad := range map[string]bookmark.Bookmark{
		"no target":  {Title: "t", SaveCount: 1},
		"bad target": {TargetRef: "not a ref", Title: "t", SaveCount: 1},
		"no title":   {TargetRef: "https://example.com", SaveCount: 1},
		"zero saves": {TargetRef: "https://example.com", Title: "t"},
		"media type": {TargetRef: "https://example.com", Title: "t", SaveCount: 1, MediaType: "Article!"},
		"bad ref":    {TargetRef: "https://example.com", Title: "t", SaveCount: 1, Refs: []string{"x y"}},
		"long note":  {TargetRef: "https://example.com", Title: "t", SaveCount: 1, Note: strings.Repeat("n", 16385)},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestID(t *testing.T) {
	a := bookmark.ID("user/a/bookmarks", "https://Example.com/post?utm_source=x", "")
	b := bookmark.ID("user/a/bookmarks", "https://example.com/post#top", "")
	if a != b || !regexp.MustCompile(`^[0-7][0-9A-HJKMNP-TV-Z]{25}$`).MatchString(a) {
		t.Fatalf("ids %s %s", a, b)
	}
	if bookmark.ID("user/b/bookmarks", "https://example.com/post", "") == a || bookmark.ID("user/a/bookmarks", "https://example.com/post", a) == a {
		t.Fatal("namespace and seed must change the id")
	}
}

func TestMerge(t *testing.T) {
	target := ref.Ref("https://example.com/post")
	t0 := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	b, r := bookmark.Merge(bookmark.Bookmark{}, bookmark.Incoming{SaveID: "s1", At: t0, By: "app", Title: "Post",
		Description: "First description", Note: "first note", Refs: []string{"tracker.task:T-1"},
		Correlation: objects.Correlation{Project: "p1", Task: "t1"}}, target)
	if !r.Counted || b.SaveCount != 1 || b.FirstSavedAt != b.LastSavedAt || b.Note != "first note" || b.Title != "Post" {
		t.Fatalf("first save: %+v %+v", b, r)
	}
	// A replay of the same save changes nothing.
	again, r := bookmark.Merge(b, bookmark.Incoming{SaveID: "s1", At: t0.Add(time.Hour), Title: "Other"}, target)
	if r.Counted || again.SaveCount != 1 || again.Title != "Post" {
		t.Fatalf("replay counted: %+v", again)
	}
	// A distinct save: counted, merged.
	b, r = bookmark.Merge(b, bookmark.Incoming{SaveID: "s2", At: t0.Add(2 * time.Hour), By: "agent", Title: "",
		Description: "Second description", Note: "second note", Refs: []string{"tracker.task:T-1", "git:o/r"},
		Correlation: objects.Correlation{Task: "t2", Agent: "a1"}, ImageURL: "https://example.com/i.png"}, target)
	if !r.Counted || b.SaveCount != 2 || b.Title != "Post" || b.SavedBy != "agent" || b.Note != "second note" || len(b.Notes) != 2 {
		t.Fatalf("second save: %+v", b)
	}
	if !r.DescriptionChanged || r.PreviousDescription != "First description" || b.Description != "Second description" {
		t.Fatalf("description: %+v / %q", r, b.Description)
	}
	if b.Correlation != (objects.Correlation{Project: "p1", Task: "t2", Agent: "a1"}) {
		t.Fatalf("correlation %+v", b.Correlation)
	}
	if len(b.Refs) != 2 || b.ImageURL == "" || b.FirstSavedAt == b.LastSavedAt {
		t.Fatalf("refs/images/times %+v", b)
	}
	// The first note again: merged into the latest, not duplicated.
	b, _ = bookmark.Merge(b, bookmark.Incoming{SaveID: "s3", At: t0.Add(3 * time.Hour), Note: "first note"}, target)
	if len(b.Notes) != 2 || b.Note != "first note" || b.Notes[1].Text != "first note" || b.SaveCount != 3 {
		t.Fatalf("duplicate note: %+v", b.Notes)
	}
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
	// Without a title the target is the title.
	if b, _ := bookmark.Merge(bookmark.Bookmark{}, bookmark.Incoming{SaveID: "x", At: t0}, "tracker.task:T-9"); b.Title != "tracker.task:T-9" {
		t.Fatalf("title %q", b.Title)
	}
}

func TestMergeLateSave(t *testing.T) {
	target := ref.Ref("https://example.com/post")
	t0 := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	b, _ := bookmark.Merge(bookmark.Bookmark{}, bookmark.Incoming{SaveID: "new", At: t0, Title: "New title",
		Description: "new", Note: "new note", Correlation: objects.Correlation{Task: "t-new"}}, target)
	// An older save arriving late: counted, fills empty fields, wins nothing.
	b, r := bookmark.Merge(b, bookmark.Incoming{SaveID: "old", At: t0.Add(-time.Hour), Title: "Old title",
		Description: "old", Site: "Example", Note: "old note", Correlation: objects.Correlation{Task: "t-old", Project: "p"}}, target)
	if !r.Counted || r.DescriptionChanged || b.SaveCount != 2 {
		t.Fatalf("late save: %+v %+v", b, r)
	}
	if b.Title != "New title" || b.Description != "new" || b.Site != "Example" || b.Note != "new note" {
		t.Fatalf("late save overrode: %+v", b)
	}
	if b.Correlation != (objects.Correlation{Task: "t-new", Project: "p"}) {
		t.Fatalf("correlation %+v", b.Correlation)
	}
	if b.FirstSavedAt != t0.Add(-time.Hour).Format(time.RFC3339Nano) || b.LastSavedAt != t0.Format(time.RFC3339Nano) {
		t.Fatalf("times %s %s", b.FirstSavedAt, b.LastSavedAt)
	}
	if len(b.Notes) != 2 || b.Notes[0].Text != "old note" || b.Saves[0].ID != "old" {
		t.Fatalf("order %+v %+v", b.Notes, b.Saves)
	}
}
