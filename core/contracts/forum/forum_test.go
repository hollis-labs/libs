package forum_test

import (
	"encoding/json"
	"testing"

	"github.com/hollis-labs/libs/core/contracts/forum"
	"github.com/hollis-labs/libs/core/contracts/objects"
)

// Definition hashes of forum/1, thread/1 and post/1. A published version
// never changes, so a change here needs a new Version.
var wantHashes = map[string]string{
	"forum/1":  "5fa9cacb336a1f24ff0d43bb76d05a952a14b7704b1795842adebc35c047dcd6",
	"thread/1": "f53927d0e7af2e13ac38363659fa7c0cf38b9382e2cd979d98b7ba311a2eba4b",
	"post/1":   "33b329821d62d13d778c4011f76653578016c24cf65a491f0a4ca6c85fe49126",
}

func TestDefinitionHashes(t *testing.T) {
	for _, c := range []*objects.Compiled{forum.ForumKind.Compiled(), forum.ThreadKind.Compiled(), forum.PostKind.Compiled()} {
		if got := c.Hash(); got != wantHashes[c.Ref().String()] {
			t.Errorf("%s hash = %s, want %s", c.Ref(), got, wantHashes[c.Ref().String()])
		}
	}
}

func TestDefinitions(t *testing.T) {
	reg := objects.NewRegistry()
	for _, d := range forum.Definitions() {
		if _, err := reg.Register(d, objects.SourceCode); err != nil {
			t.Fatal(err)
		}
	}
	f, _ := forum.ForumKind.Compiled().Edge(forum.EdgeHas)
	if f.Ordered || f.Inverse != forum.EdgeForum || !f.AllowsTarget(forum.ThreadName) || f.AllowsTarget(forum.PostName) {
		t.Fatalf("forum has %+v", f)
	}
	th, _ := forum.ThreadKind.Compiled().Edge(forum.EdgeHas)
	if !th.Ordered || th.Inverse != forum.EdgeThread || !th.AllowsTarget(forum.PostName) || th.AllowsTarget(forum.ThreadName) {
		t.Fatalf("thread has %+v", th)
	}
	r, _ := forum.PostKind.Compiled().Edge(forum.EdgeReplyTo)
	if r.Cardinality != objects.One || r.Inverse != forum.EdgeReplies || !r.AllowsTarget(forum.PostName) {
		t.Fatalf("post reply_to %+v", r)
	}
	if forum.PostKind.Def().Lifecycle.Mutability != objects.Revisioned ||
		forum.ThreadKind.Def().Lifecycle.Mutability != objects.Mutable ||
		forum.ForumKind.Def().Lifecycle.Mutability != objects.Mutable {
		t.Fatal("lifecycles")
	}
}

func TestRoundTrip(t *testing.T) {
	fo := forum.Forum{Name: "Ops", Slug: "ops", Description: "Operations talk"}
	raw, _ := json.Marshal(fo)
	if got, err := forum.ParseForum(raw); err != nil || got != fo {
		t.Fatalf("forum: %+v %v", got, err)
	}
	th := forum.Thread{Title: "Deploy window", Status: forum.Locked, Pinned: true}
	raw, _ = json.Marshal(th)
	if got, err := forum.ParseThread(raw); err != nil || got != th {
		t.Fatalf("thread: %+v %v", got, err)
	}
	p := forum.Post{Body: "Tuesday works.", Format: forum.PlainText}
	raw, _ = json.Marshal(p)
	if got, err := forum.ParsePost(raw); err != nil || got != p {
		t.Fatalf("post: %+v %v", got, err)
	}
}

func TestValidate(t *testing.T) {
	if err := (forum.Forum{}).Validate(); err == nil {
		t.Error("forum without a name")
	}
	if err := (forum.Thread{Title: "x", Status: "closed"}).Validate(); err == nil {
		t.Error("thread with an unknown status")
	}
	if err := (forum.Post{}).Validate(); err == nil {
		t.Error("empty post")
	}
	for _, raw := range []string{`{"body":"x","thread":"01J"}`, `{"body":"x","format":"html"}`} {
		if _, err := forum.ParsePost([]byte(raw)); err == nil {
			t.Errorf("%s: expected an error", raw)
		}
	}
}
