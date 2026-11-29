package pipeline_test

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hollis-labs/libs/agent/desk"
	"github.com/hollis-labs/libs/agent/pipeline"
	"github.com/hollis-labs/libs/agent/pipeline/pipelinetest"
)

func ptr[T any](v T) *T { return &v }
func errorCode(t *testing.T, err error, want string) {
	t.Helper()
	var p *pipeline.Error
	if !errors.As(err, &p) || p.Code != want {
		t.Fatalf("error %v, want %s", err, want)
	}
}
func TestCanonicalPreservesRevisionAndSortsKeys(t *testing.T) {
	b, err := pipeline.Canonical(map[string]any{"z": uint64(18446744073709551615), "a": "<hello>&"})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"a":"<hello>&","z":18446744073709551615}` {
		t.Fatalf("canonical JSON: %s", b)
	}
}
func TestDigestBoundaries(t *testing.T) {
	b := pipelinetest.Bundle(t, 1)
	original := b.Digest
	b.CreatedAt = b.CreatedAt.Add(time.Hour)
	b.Digest = "ignored"
	got, err := pipeline.Digest(&b)
	if err != nil || got != original {
		t.Fatalf("excluded fields changed digest: %s %v", got, err)
	}
	b.Revision++
	got, err = pipeline.Digest(b)
	if err != nil || got == original {
		t.Fatal("revision not bound by digest")
	}
	s := b.Scopes[0].Snapshot
	id := s.ID
	s.ID = "ignored"
	if got, err := pipeline.SnapshotID(s); err != nil || got != id {
		t.Fatal("snapshot id hashes itself")
	}
	s.ToolsRestricted = true
	if got, _ := pipeline.SnapshotID(s); got == id {
		t.Fatal("restricted-empty collapsed into unrestricted")
	}
}
func TestDecisionIdentityAndSafety(t *testing.T) {
	d := pipelinetest.Decision(t, "message-one")
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	other := pipeline.DecisionID(d.Seat, d.Session, "another-conversation", *d.RunID, d.Subject)
	if other == d.ID {
		t.Fatal("conversation reset collided")
	}
	for name, mutate := range map[string]func(*pipeline.Decision){"must surface": func(d *pipeline.Decision) { d.MustSurface = true; d.WouldDo.Action = "digest" }, "applied": func(d *pipeline.Decision) { d.Applied = &pipeline.Outcome{} }, "partial confidence": func(d *pipeline.Decision) { d.Completeness = "aborted" }, "lossy": func(d *pipeline.Decision) { d.Completeness = "lossy" }, "wrong gating facet": func(d *pipeline.Decision) { d.GatingFacet = "kind" }, "unmarked stale": func(d *pipeline.Decision) { d.Context.RequiredRevision = 2 }, "ambiguous subject": func(d *pipeline.Decision) { d.Subject.Key = "message|two" }, "excerpt overflow": func(d *pipeline.Decision) { d.Output.Excerpt = strings.Repeat("界", 281) }, "hidden failure": func(d *pipeline.Decision) { d.Classified[0].Label = "failure" }} {
		t.Run(name, func(t *testing.T) {
			d := pipelinetest.Decision(t, "message-one")
			mutate(&d)
			if err := d.Validate(); err == nil {
				t.Fatal("accepted invalid decision")
			}
		})
	}
	d.Completeness = "aborted"
	d.Confidence = .5
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	d = pipelinetest.Decision(t, "message-recovered")
	d.RunID = nil
	d.SourceRunID = ptr("source-run")
	d.Correlation = "recovered"
	d.Completeness = "recovered"
	d.ID = pipeline.DecisionID(d.Seat, d.Session, d.ConversationID, "", d.Subject)
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
}
func TestStrictDecode(t *testing.T) {
	b := pipelinetest.Bundle(t, 1)
	raw, _ := json.Marshal(b)
	var got pipeline.PolicyBundle
	if err := pipeline.Decode(raw, &got); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{"unknown": strings.Replace(string(raw), `"mode":"shadow"`, `"mode":"shadow","auto_apply":true`, 1), "nested unknown": strings.Replace(string(raw), `"tools_restricted":false`, `"tools_restricted":false,"tools_glob":"*"`, 1), "duplicate": strings.Replace(string(raw), `"mode":"shadow"`, `"mode":"shadow","mode":"off"`, 1), "case": strings.Replace(string(raw), `"writer":`, `"Writer":`, 1), "missing": strings.Replace(string(raw), `"mode":"shadow",`, ``, 1), "null boolean": strings.Replace(string(raw), `"tools_restricted":false`, `"tools_restricted":null`, 1), "trailing": string(raw) + ` {}`, "unknown enum": strings.Replace(string(raw), `"mode":"shadow"`, `"mode":"auto"`, 1)}
	for name, s := range cases {
		t.Run(name, func(t *testing.T) {
			if err := pipeline.Decode([]byte(s), &got); err == nil {
				t.Fatal("strict decoder accepted invalid input")
			}
		})
	}
}
func TestRestrictionRoundTripAndScopeExpiry(t *testing.T) {
	b := pipelinetest.Bundle(t, 1)
	seat := b.Scopes[0]
	seat.Scope = pipeline.Scope{Kind: "seat", ID: "seat"}
	seat.Snapshot.ToolsRestricted = true
	seat.Snapshot.ToolsOnly = []string{"read"}
	seat.Snapshot.ID, _ = pipeline.SnapshotID(seat.Snapshot)
	session := seat
	session.Scope = pipeline.Scope{Kind: "session", ID: "session"}
	session.ValidUntil = ptr(pipelinetest.Now().Add(time.Minute))
	session.Snapshot.ToolsOnly = []string{}
	session.Snapshot.ID, _ = pipeline.SnapshotID(session.Snapshot)
	b.Scopes = append(b.Scopes, seat, session)
	pipelinetest.Seal(t, &b)
	raw, _ := json.Marshal(b)
	var got pipeline.PolicyBundle
	if err := pipeline.Decode(raw, &got); err != nil {
		t.Fatal(err)
	}
	if err := got.Validate(); err != nil {
		t.Fatal(err)
	}
	s := pipeline.ResolveScope(got, "seat", "session", pipelinetest.Now())
	if !s.Snapshot.ToolsRestricted || len(s.Snapshot.ToolsOnly) != 0 || s.Snapshot.AllowsTool("read", nil) {
		t.Fatal("empty restriction was lost")
	}
	for _, n := range pipeline.SafetyFloor() {
		if !s.Snapshot.AllowsTool(n, nil) {
			t.Fatalf("floor %s denied", n)
		}
	}
	if !s.Snapshot.AllowsTool("host_floor", []string{"host_floor"}) {
		t.Fatal("host floor denied")
	}
	s = pipeline.ResolveScope(got, "seat", "session", *session.ValidUntil)
	if s.Scope.Kind != "seat" || !s.Snapshot.AllowsTool("read", nil) {
		t.Fatal("expiry did not fall back to seat")
	}
	if s := pipeline.ResolveScope(got, "other", "other", pipelinetest.Now()); s.Scope.Kind != "default" {
		t.Fatal("missing default fallback")
	}
	floor := pipeline.SafetyFloor()
	floor[0] = "removed"
	if pipeline.SafetyFloor()[0] != "card_ask" {
		t.Fatal("mutable global floor")
	}
}
func TestTighterErrata(t *testing.T) {
	for _, tt := range []struct {
		name           string
		saved, applied pipeline.ContextSnapshot
		want           bool
	}{
		{"new restriction", pipeline.ContextSnapshot{ToolsRestricted: true}, pipeline.ContextSnapshot{}, true},
		{"strict subset", pipeline.ContextSnapshot{ToolsRestricted: true, ToolsOnly: []string{"a"}}, pipeline.ContextSnapshot{ToolsRestricted: true, ToolsOnly: []string{"a", "b"}}, true},
		{"empty subset", pipeline.ContextSnapshot{ToolsRestricted: true}, pipeline.ContextSnapshot{ToolsRestricted: true, ToolsOnly: []string{"a"}}, true},
		{"equal sets", pipeline.ContextSnapshot{ToolsRestricted: true, ToolsOnly: []string{"b", "a", "a"}}, pipeline.ContextSnapshot{ToolsRestricted: true, ToolsOnly: []string{"a", "b"}}, false},
		{"incomparable", pipeline.ContextSnapshot{ToolsRestricted: true, ToolsOnly: []string{"a"}}, pipeline.ContextSnapshot{ToolsRestricted: true, ToolsOnly: []string{"b"}}, false},
		{"loosen", pipeline.ContextSnapshot{}, pipeline.ContextSnapshot{ToolsRestricted: true}, false},
		{"both deny all", pipeline.ContextSnapshot{ToolsRestricted: true}, pipeline.ContextSnapshot{ToolsRestricted: true}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := pipeline.Tighter(tt.saved, tt.applied); got != tt.want {
				t.Fatalf("Tighter=%v want %v", got, tt.want)
			}
		})
	}
}
func TestPolicyRejectsUnsafeShape(t *testing.T) {
	for name, mutate := range map[string]func(*pipeline.PolicyBundle){"glob": func(b *pipeline.PolicyBundle) { b.Floor = []string{"tool*"} }, "missing default": func(b *pipeline.PolicyBundle) { b.Scopes = nil }, "duplicate scope": func(b *pipeline.PolicyBundle) { b.Scopes = append(b.Scopes, b.Scopes[0]) }, "expiring default": func(b *pipeline.PolicyBundle) { b.Scopes[0].ValidUntil = ptr(pipelinetest.Now()) }, "unsupported gate": func(b *pipeline.PolicyBundle) { b.Facets["kind"] = pipeline.FacetPolicy{Gate: "auto", Threshold: .7} }, "threshold": func(b *pipeline.PolicyBundle) { b.Facets["kind"] = pipeline.FacetPolicy{Gate: "shadow", Threshold: 0} }, "unknown named delivery": func(b *pipeline.PolicyBundle) {
		s := &b.Scopes[0].Snapshot
		s.Delivery = "unknown"
		s.ID, _ = pipeline.SnapshotID(*s)
	}, "stranded digest": func(b *pipeline.PolicyBundle) { b.Delivery.Owner = desk.Policy{Default: desk.Digest, Quiet: true} }} {
		t.Run(name, func(t *testing.T) {
			b := pipelinetest.Bundle(t, 1)
			mutate(&b)
			b.Digest, _ = pipeline.Digest(b)
			if err := b.Validate(); err == nil {
				t.Fatal("accepted invalid bundle")
			}
		})
	}
}
func TestPatchIsolationAndClosedOperations(t *testing.T) {
	base := pipelinetest.Bundle(t, 4)
	rule := pipeline.ClassRule{ID: "status", Name: "Status", Why: "Batch status", Enabled: true, Contains: "Built", Kind: "notice", Urgency: "low"}
	ops := []pipeline.PatchOp{{Op: "add_owner_rule", Index: ptr(0), Rule: &rule}, {Op: "set_facet", Facet: "kind", Policy: &pipeline.FacetPolicy{Gate: "off", Threshold: .9}}, {Op: "add_delivery_rule", Index: ptr(0), DeliveryRule: &desk.Rule{Name: "digest-status", When: desk.Match{Kinds: []desk.ItemKind{desk.ItemNotice}}, Do: desk.Digest}}}
	after, err := pipeline.ApplyPatch(base, ops)
	if err != nil {
		t.Fatal(err)
	}
	if len(base.OwnerRules) != 0 || len(base.Delivery.Owner.Rules) != 0 || base.Facets["kind"].Gate != "shadow" {
		t.Fatal("input mutated")
	}
	if after.Revision != base.Revision || after.Digest == base.Digest || !reflect.DeepEqual(after.Scopes, base.Scopes) || !reflect.DeepEqual(after.Floor, base.Floor) {
		t.Fatal("patch altered fields outside allowed scope")
	}
	after.OwnerRules[0].Name = "changed"
	after.Delivery.Owner.Rules[0].When.Kinds[0] = desk.ItemFailure
	if rule.Name != "Status" || ops[2].DeliveryRule.When.Kinds[0] != desk.ItemNotice {
		t.Fatal("patch result aliases op payload")
	}
	for name, op := range map[string]pipeline.PatchOp{"context": {Op: "set_context"}, "floor": {Op: "set_floor"}, "hidden field": {Op: "remove_owner_rule", RuleID: "status", Policy: &pipeline.FacetPolicy{}}, "auto": {Op: "set_facet", Facet: "kind", Policy: &pipeline.FacetPolicy{Gate: "auto", Threshold: .7}}, "missing rule": {Op: "remove_owner_rule", RuleID: "absent"}, "out of bounds": {Op: "add_owner_rule", Index: ptr(2), Rule: &rule}} {
		t.Run(name, func(t *testing.T) {
			if _, err := pipeline.ApplyPatch(base, []pipeline.PatchOp{op}); err == nil {
				t.Fatal("accepted unsafe op")
			}
		})
	}
	remove := []pipeline.PatchOp{{Op: "remove_owner_rule", RuleID: "status"}, {Op: "remove_delivery_rule", Name: "digest-status"}}
	if _, err := pipeline.ApplyPatch(after, remove); err == nil {
		t.Fatal("accepted tampered bundle with stale digest")
	}
}
func TestEventPayloadAndFeedback(t *testing.T) {
	d := pipelinetest.Decision(t, "message-one")
	event := pipeline.Event{Schema: pipeline.EventSchema, Seq: d.Sequence, Type: "decision.created", At: pipelinetest.Now(), Decision: &d}
	if err := event.Validate(); err != nil {
		t.Fatal(err)
	}
	event.Hello = &pipeline.Hello{}
	if err := event.Validate(); err == nil {
		t.Fatal("multiple event payloads accepted")
	}
	f := pipeline.FeedbackRequest{ClientRequestID: "request", Verdict: "wrong", Scope: "log-only", Corrected: pipeline.Correction{Transform: "summary"}}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	f.Scope = "seat"
	errorCode(t, f.Validate(), "scope_unsupported")
	f.Scope = "log-only"
	f.Comment = strings.Repeat("x", 4097)
	errorCode(t, f.Validate(), "payload_too_large")
}
func TestReplacementOrderingAndErrors(t *testing.T) {
	b := pipelinetest.Bundle(t, 21)
	for _, rev := range []uint64{19, 20} {
		_, err := pipeline.CheckReplacement(&b, pipelinetest.Bundle(t, rev), false)
		errorCode(t, err, "stale_revision")
	}
	replayed, err := pipeline.CheckReplacement(&b, b, false)
	if err != nil || !replayed {
		t.Fatal("identical replacement not replayed")
	}
	other := pipelinetest.Bundle(t, 22)
	other.Writer = "other"
	pipelinetest.Seal(t, &other)
	_, err = pipeline.CheckReplacement(&b, other, false)
	errorCode(t, err, "writer_mismatch")
	if _, err = pipeline.CheckReplacement(&b, other, true); err != nil {
		t.Fatal(err)
	}
}
func TestReplayDigestAndCandidateBinding(t *testing.T) {
	b := pipelinetest.Bundle(t, 1)
	ops := []pipeline.PatchOp{{Op: "set_facet", Facet: "kind", Policy: &pipeline.FacetPolicy{Gate: "off", Threshold: .7}}}
	base := pipeline.Base{Revision: 1, Digest: b.Digest}
	candidate, err := pipeline.CandidateDigest(base, ops)
	if err != nil {
		t.Fatal(err)
	}
	c := pipeline.Candidate{ID: "one", State: "draft", Base: base, Ops: ops}
	d, _ := pipeline.Digest(c)
	if d != candidate {
		t.Fatal("candidate digest differs from replay input digest")
	}
	c.ID = "two"
	c.State = "approved"
	d, _ = pipeline.Digest(c)
	if d != candidate {
		t.Fatal("candidate metadata changed replay target")
	}
	after, err := pipeline.ApplyPatch(b, ops)
	if err != nil {
		t.Fatal(err)
	}
	r := pipeline.ReplayReport{Schema: pipeline.ReplaySchema, ID: "one", Base: base, CandidateDigest: candidate, AfterDigest: after.Digest, Decider: pipeline.Basis{Classifier: "rules/1", Delivery: "desk@v0.1.0", Steer: "v0.2.0"}, Window: pipeline.ReplayWindow{Requested: 200}, Confidence: pipeline.ReplayConfidence{Kind: "heuristic_rule_confidence"}, Sample: []pipeline.ReplaySample{{DecisionID: "one", Before: "now", After: "digest"}, {DecisionID: "two", Before: "digest", After: "now"}}}
	r.Digest, err = pipeline.Digest(r)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Validate(); err != nil {
		t.Fatal(err)
	}
	original := r.Digest
	r.ID = "new"
	r.Sample[0], r.Sample[1] = r.Sample[1], r.Sample[0]
	r.Sample[0].DecisionID = "new-id"
	got, _ := pipeline.Digest(r)
	if got != original {
		t.Fatal("report identity/order changes digest")
	}
	r.MustSurfaceViolations = 1
	got, _ = pipeline.Digest(r)
	if got == original {
		t.Fatal("report invariant violations not bound")
	}
}
func TestProtocolVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct {
		Decision struct {
			Seat, Session, Conversation, Run string
			Subject                          pipeline.Subject
			ID                               string
		}
		Policy          pipeline.PolicyBundle
		SnapshotID      string
		CandidateDigest string
		Ops             []pipeline.PatchOp
		AfterDigest     string
	}
	if err = json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	v := vectors.Decision
	if got := pipeline.DecisionID(v.Seat, v.Session, v.Conversation, v.Run, v.Subject); got != v.ID {
		t.Fatalf("identity vector got %s", got)
	}
	if err = vectors.Policy.Validate(); err != nil {
		t.Fatal(err)
	}
	if got, _ := pipeline.SnapshotID(vectors.Policy.Scopes[0].Snapshot); got != vectors.SnapshotID {
		t.Fatalf("snapshot vector got %s", got)
	}
	base := pipeline.Base{Revision: vectors.Policy.Revision, Digest: vectors.Policy.Digest}
	if got, _ := pipeline.CandidateDigest(base, vectors.Ops); got != vectors.CandidateDigest {
		t.Fatalf("candidate vector got %s", got)
	}
	after, err := pipeline.ApplyPatch(vectors.Policy, vectors.Ops)
	if err != nil || after.Digest != vectors.AfterDigest {
		t.Fatalf("patch vector %+v %v", after, err)
	}
}

func TestWireFixtures(t *testing.T) {
	for _, tt := range []struct {
		file  string
		value interface{ Validate() error }
	}{
		{"retention-gap.json", &pipeline.Event{}}, {"replay.json", &pipeline.ReplayReport{}}, {"error.json", &pipeline.Error{}},
	} {
		t.Run(tt.file, func(t *testing.T) {
			b, err := os.ReadFile("testdata/" + tt.file)
			if err != nil {
				t.Fatal(err)
			}
			if err = pipeline.Decode(b, tt.value); err != nil {
				t.Fatal(err)
			}
			if err = tt.value.Validate(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestSchemaDocumentsClosedRecords(t *testing.T) {
	schema := pipeline.Schemas()
	defs := schema["$defs"].(map[string]any)
	for name, value := range defs {
		s := value.(map[string]any)
		if s["additionalProperties"] != false {
			t.Fatalf("%s permits undeclared fields", name)
		}
	}
	// Embedded Go records must be flattened into one closed wire object.
	props := defs["DecisionSummary"].(map[string]any)["properties"].(map[string]any)
	if props["id"] == nil || props["feedback_count"] == nil {
		t.Fatal("list row lost its embedded decision")
	}
	summary := pipeline.DecisionSummary{Decision: pipelinetest.Decision(t, "summary-message")}
	summary.Applied = &pipeline.Outcome{Action: "now", Transform: "none"}
	if err := summary.Validate(); err == nil {
		t.Fatal("shadow summary accepted applied effects")
	}
	ts := pipeline.TypeScript()
	if !strings.Contains(ts, `"run_id": string | null;`) {
		t.Fatal("nullable run IDs absent from generated TS")
	}
}
