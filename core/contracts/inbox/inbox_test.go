package inbox_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/hollis-labs/libs/core/contracts/inbox"
	"github.com/hollis-labs/libs/core/contracts/objects"
)

// The inbox-item/1 definition hash. A published version never changes, so a
// change here needs a new Version.
const wantHash = "6a4a0b0e34b94b5deaf3291a0d8bf04b38ea3732b7c2c299a12c34cb1b50325c"

func TestDefinitionHash(t *testing.T) {
	if got := inbox.Kind.Hash(); got != wantHash {
		t.Fatalf("inbox-item/1 hash = %s, want %s", got, wantHash)
	}
}

func TestDefinition(t *testing.T) {
	c := inbox.Kind.Compiled()
	if c.Ref().String() != "inbox-item/1" || c.Def().Lifecycle.Mutability != objects.Revisioned {
		t.Fatalf("%s %s", c.Ref(), c.Def().Lifecycle.Mutability)
	}
	e, ok := c.Edge(inbox.EdgeSubject)
	if !ok || e.Cardinality != objects.One || e.Inverse != inbox.EdgeInboxItems || !e.AllowsTarget("document") {
		t.Fatalf("subject %+v", e)
	}
}

func TestStatusFlow(t *testing.T) {
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	it := inbox.Item{Title: "New source: example.com", Status: inbox.New, Reasons: []string{"new-source", "low-confidence"}}
	if err := it.Validate(); err != nil {
		t.Fatal(err)
	}
	if !inbox.CanTransition(it.Status, inbox.Accepted) {
		t.Fatal("new -> accepted")
	}
	acc := it.Decide(inbox.Accepted, "user:c", "looks fine", at)
	if err := acc.Validate(); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(acc)
	back, err := inbox.Parse(raw)
	if err != nil || !reflect.DeepEqual(back, acc) {
		t.Fatalf("round trip: %+v %v", back, err)
	}
	if !acc.Status.Decided() || it.Status.Decided() {
		t.Fatal("Decided")
	}

	// A decision needs a reviewer and a time.
	for _, bad := range []inbox.Item{
		{Title: "x", Status: inbox.Accepted},
		{Title: "x", Status: inbox.Rejected, Reviewer: "user:c"},
		{Title: "x", Status: inbox.Rejected, DecidedAt: &at},
		{Title: "x", Status: "pending"},
		{Title: "x"},
		{Title: "x", Status: inbox.New, Reasons: []string{"a", "a"}},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%+v: expected an error", bad)
		}
	}
	if err := (inbox.Item{Title: "x", Status: inbox.Archived}).Validate(); err != nil {
		t.Errorf("archived without a decision: %v", err)
	}

	for _, tc := range []struct {
		from, to inbox.Status
		ok       bool
	}{
		{inbox.New, inbox.Rejected, true},
		{inbox.New, inbox.Archived, true},
		{inbox.Accepted, inbox.Rejected, true},
		{inbox.Rejected, inbox.Archived, true},
		{inbox.Accepted, inbox.New, false},
		{inbox.Archived, inbox.New, false},
		{inbox.Archived, inbox.Archived, false},
		{"bogus", inbox.New, false},
	} {
		if got := inbox.CanTransition(tc.from, tc.to); got != tc.ok {
			t.Errorf("%s -> %s = %v", tc.from, tc.to, got)
		}
	}
}
