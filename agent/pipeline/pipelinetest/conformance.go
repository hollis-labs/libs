// Package pipelinetest supplies protocol fixtures and reusable behavioral tests
// for a consumer's policy, decision, event and feedback persistence adapter.
// Each factory invocation must return a fresh isolated backend. It owns cleanup.
package pipelinetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hollis-labs/libs/agent/pipeline"
)

// Backend adapts a consumer's real storage/API implementation. Observe atomically
// assigns the decision's sequence, stores it and appends its event exactly once.
// Events returns durable events after a cursor (an optional hello is ignored).
// RetainEventsFrom is a test-only retention hook, not a public application API.
type Backend interface {
	InstallPolicy(context.Context, pipeline.PolicyBundle, bool) (pipeline.Ack, error)
	CurrentPolicy(context.Context) (pipeline.PolicyBundle, error)
	Observe(context.Context, pipeline.Decision) (stored pipeline.Decision, inserted bool, err error)
	Decisions(context.Context) (pipeline.Decisions, error)
	Events(context.Context, uint64) ([]pipeline.Event, error)
	RecordFeedback(context.Context, string, pipeline.FeedbackRequest) (pipeline.Feedback, error)
	RetainEventsFrom(context.Context, uint64) error
}

// Now is a deterministic fixture timestamp, never the runtime wall clock.
func Now() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }

// Bundle constructs a valid policy with the mandatory shared floor and two shadow facets.
func Bundle(t testing.TB, revision uint64) pipeline.PolicyBundle {
	t.Helper()
	s := pipeline.ContextSnapshot{Why: "default", Sources: []pipeline.SnapshotSource{}, Slots: []string{}, Clues: []string{}, ToolsOnly: []string{}}
	var err error
	s.ID, err = pipeline.SnapshotID(s)
	if err != nil {
		t.Fatal(err)
	}
	b := pipeline.PolicyBundle{Schema: pipeline.PolicySchema, Writer: "fixture-writer", Revision: revision, CreatedAt: Now(), Mode: "shadow", Facets: map[string]pipeline.FacetPolicy{"kind": {Gate: "shadow", Threshold: 0.7}, "urgency": {Gate: "shadow", Threshold: 0.7}}, OwnerRules: []pipeline.ClassRule{}, Floor: pipeline.SafetyFloor(), Scopes: []pipeline.ScopedSnapshot{{Scope: pipeline.Scope{Kind: "default"}, Snapshot: s}}}
	Seal(t, &b)
	return b
}

// Seal recomputes a fixture policy's digest and validates it.
func Seal(t testing.TB, b *pipeline.PolicyBundle) {
	t.Helper()
	var err error
	b.Digest, err = pipeline.Digest(*b)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Validate(); err != nil {
		t.Fatal(err)
	}
}

// Decision constructs a deterministic complete message observation. Backends
// replace its fixture sequence with the committed event sequence on insertion.
func Decision(t testing.TB, message string) pipeline.Decision {
	t.Helper()
	b := Bundle(t, 1)
	run := "run-fixture"
	sub := pipeline.Subject{Kind: "message", Key: message}
	d := pipeline.Decision{Schema: pipeline.DecisionSchema, ID: pipeline.DecisionID("seat-fixture", "session-fixture", "conversation-fixture", run, sub), Sequence: 1, ObservedAt: Now(), CreatedAt: Now(), Mode: "shadow", Seat: "seat-fixture", Session: "session-fixture", ConversationID: "conversation-fixture", RunID: &run, Correlation: "run", Subject: sub, MessageID: message, PartIDs: []string{"part-fixture"}, Completeness: "complete", Output: pipeline.Output{Excerpt: "hello", Chars: 5, SHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", KindHint: "assistant_text"}, Classified: []pipeline.Facet{{Facet: "kind", Label: "result", P: 0.8, Judge: "rules/1", Alts: []pipeline.Alternative{}, Gate: pipeline.Gate{Gate: "shadow", Outcome: "record", Threshold: 0.7}}, {Facet: "urgency", Label: "low", P: 0.7, Judge: "rules/1", Alts: []pipeline.Alternative{}, Gate: pipeline.Gate{Gate: "shadow", Outcome: "record", Threshold: 0.7}}}, Confidence: 0.7, GatingFacet: "urgency", Context: pipeline.DecisionContext{SnapshotID: b.Scopes[0].Snapshot.ID, Why: "default", Scope: pipeline.Scope{Kind: "default"}, RequiredRevision: 1}, Policy: pipeline.DecisionPolicy{Revision: 1, Digest: b.Digest, Layer: "default", Rule: "default", Why: "default delivery"}, WouldDo: pipeline.Outcome{Action: "now", Transform: "none", Release: "immediately"}, MustSurfaceReasons: []string{}, Basis: pipeline.Basis{Classifier: "rules/1", Delivery: "desk@v0.1.0", Steer: "v0.2.0"}}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	return d
}
func code(t testing.TB, err error, want string) {
	t.Helper()
	var p *pipeline.Error
	if !errors.As(err, &p) || p.Code != want {
		t.Fatalf("got error %v; want %s", err, want)
	}
}
func durable(events []pipeline.Event) []pipeline.Event {
	out := []pipeline.Event{}
	for _, e := range events {
		if e.Type != "hello" {
			out = append(out, e)
		}
	}
	return out
}

// Run executes behavioral conformance, including replacement ordering, atomic
// rejection, stable decision deduplication, feedback idempotency and cursor gaps.
// Live chat-stream timing, UI, process restart and runtime tool execution belong
// to consumer integration tests; this suite does not claim to verify them.
func Run(t *testing.T, newBackend func(*testing.T) Backend) {
	t.Helper()
	t.Run("policy-replacement", func(t *testing.T) {
		ctx := context.Background()
		h := newBackend(t)
		b := Bundle(t, 21)
		ack, err := h.InstallPolicy(ctx, b, false)
		if err != nil {
			t.Fatal(err)
		}
		if ack.Replayed || ack.AppliedRevision != 21 || ack.AppliedDigest != b.Digest {
			t.Fatalf("bad ack: %+v", ack)
		}
		for _, rev := range []uint64{19, 20} {
			_, err = h.InstallPolicy(ctx, Bundle(t, rev), false)
			code(t, err, "stale_revision")
		}
		ack, err = h.InstallPolicy(ctx, b, false)
		if err != nil || !ack.Replayed {
			t.Fatalf("same policy must replay: %+v %v", ack, err)
		}
		changed := Bundle(t, 21)
		changed.Mode = "off"
		Seal(t, &changed)
		_, err = h.InstallPolicy(ctx, changed, false)
		code(t, err, "digest_mismatch")
		other := Bundle(t, 22)
		other.Writer = "another-writer"
		Seal(t, &other)
		_, err = h.InstallPolicy(ctx, other, false)
		code(t, err, "writer_mismatch")
		invalid := Bundle(t, 22)
		invalid.Facets["kind"] = pipeline.FacetPolicy{Gate: "auto", Threshold: 0.7}
		invalid.Digest, _ = pipeline.Digest(invalid)
		_, err = h.InstallPolicy(ctx, invalid, false)
		code(t, err, "unsupported_gate")
		got, err := h.CurrentPolicy(ctx)
		if err != nil || got.Digest != b.Digest {
			t.Fatalf("rejected policy changed state: %+v %v", got, err)
		}
		events, err := h.Events(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		applied := 0
		for _, e := range events {
			if e.Type == "policy.applied" {
				applied++
			}
		}
		if applied != 1 {
			t.Fatalf("replayed/rejected writes emitted policy events: %d", applied)
		}
		ack, err = h.InstallPolicy(ctx, other, true)
		if err != nil || ack.AppliedRevision != 22 {
			t.Fatalf("explicit writer adoption failed: %+v %v", ack, err)
		}
	})
	t.Run("decisions-feedback-and-cursors", func(t *testing.T) {
		ctx := context.Background()
		h := newBackend(t)
		b := Bundle(t, 1)
		if _, err := h.InstallPolicy(ctx, b, false); err != nil {
			t.Fatal(err)
		}
		first, inserted, err := h.Observe(ctx, Decision(t, "message-one"))
		if err != nil || !inserted {
			t.Fatalf("insert: %v %v", inserted, err)
		}
		again, inserted, err := h.Observe(ctx, Decision(t, "message-one"))
		if err != nil || inserted || again.ID != first.ID || again.Sequence != first.Sequence {
			t.Fatalf("observation retry not idempotent: %+v %v %v", again, inserted, err)
		}
		page, err := h.Decisions(ctx)
		if err != nil || len(page.Decisions) != 1 {
			t.Fatalf("page: %+v %v", page, err)
		}
		if page.Head < first.Sequence {
			t.Fatal("page head precedes included decision")
		}
		request := pipeline.FeedbackRequest{ClientRequestID: "request-one", Verdict: "wrong", Reasons: []string{"should_digest"}, Corrected: pipeline.Correction{Action: "digest"}, Scope: "log-only"}
		fb, err := h.RecordFeedback(ctx, first.ID, request)
		if err != nil || fb.Replayed {
			t.Fatalf("feedback insert: %+v %v", fb, err)
		}
		retry, err := h.RecordFeedback(ctx, first.ID, request)
		if err != nil || !retry.Replayed || retry.ID != fb.ID {
			t.Fatalf("feedback retry: %+v %v", retry, err)
		}
		request.ClientRequestID = "request-other"
		request.Scope = "everywhere"
		_, err = h.RecordFeedback(ctx, first.ID, request)
		code(t, err, "scope_unsupported")
		applied, err := h.CurrentPolicy(ctx)
		if err != nil || applied.Digest != b.Digest {
			t.Fatal("feedback changed policy")
		}
		second, _, err := h.Observe(ctx, Decision(t, "message-two"))
		if err != nil {
			t.Fatal(err)
		}
		events, err := h.Events(ctx, page.Head)
		if err != nil {
			t.Fatal(err)
		}
		events = durable(events)
		if len(events) != 2 || events[0].Type != "feedback.recorded" || events[1].Type != "decision.created" {
			t.Fatalf("resume missed or duplicated events: %+v", events)
		}
		if events[0].Seq <= page.Head || events[1].Seq <= events[0].Seq || events[1].Decision.ID != second.ID {
			t.Fatal("event order/cursor is not monotone")
		}
		overlap, err := h.Events(ctx, page.Head)
		if err != nil || len(durable(overlap)) != len(events) {
			t.Fatalf("cursor replay is unstable: %v", err)
		}
		if err = h.RetainEventsFrom(ctx, second.Sequence); err != nil {
			t.Fatal(err)
		}
		events, err = h.Events(ctx, first.Sequence)
		if err != nil {
			t.Fatal(err)
		}
		events = durable(events)
		if len(events) == 0 || events[0].Type != "gap" || events[0].Reason != "retention" || events[0].From == nil || *events[0].From != first.Sequence {
			t.Fatalf("expired cursor did not signal refetch: %+v", events)
		}
	})
}
