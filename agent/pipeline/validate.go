package pipeline

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

func invalid(format string, args ...any) error {
	return &Error{Schema: ErrorSchema, Code: "invalid_request", Message: fmt.Sprintf(format, args...), Details: map[string]any{}}
}
func problem(code, message string, details map[string]any) error {
	return &Error{Schema: ErrorSchema, Code: code, Message: message, Details: details}
}
func shape(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return invalid("invalid value: %v", err)
	}
	return checkShape(b, reflect.TypeOf(v), "$")
}
func required(name, value string) error {
	if strings.TrimSpace(value) == "" || len(value) > 4096 {
		return invalid("%s must be nonempty and at most 4096 bytes", name)
	}
	return nil
}
func probability(p float64) bool { return !math.IsNaN(p) && !math.IsInf(p, 0) && p >= 0 && p <= 1 }
func digestOK(s string) bool {
	if !strings.HasPrefix(s, "sha256:") || len(s) != 71 {
		return false
	}
	_, err := hex.DecodeString(s[7:])
	return err == nil && s == strings.ToLower(s)
}
func utc(t time.Time) bool { _, offset := t.Zone(); return !t.IsZero() && offset == 0 }
func toolNames(names []string) error {
	if len(names) > 4096 {
		return invalid("too many tool names")
	}
	for _, n := range names {
		if n == "" || strings.TrimSpace(n) != n || len(n) > 512 || strings.ContainsAny(n, "*?[\x00\r\n") {
			return invalid("invalid exact tool name %q", n)
		}
	}
	return nil
}
func (s Scope) Validate() error {
	if err := shape(s); err != nil {
		return err
	}
	if s.Kind == "default" {
		if s.ID != "" {
			return invalid("default scope must not have an id")
		}
	} else if err := required("scope.id", s.ID); err != nil {
		return err
	}
	return nil
}
func (s ContextSnapshot) Validate() error {
	if err := shape(s); err != nil {
		return err
	}
	if err := toolNames(s.ToolsOnly); err != nil {
		return err
	}
	if !s.ToolsRestricted && len(s.ToolsOnly) > 0 {
		return invalid("unrestricted snapshot must have no tools_only")
	}
	id, err := SnapshotID(s)
	if err != nil {
		return err
	}
	if id != s.ID {
		return invalid("snapshot id does not match its resolved fields")
	}
	return nil
}
func (p FacetPolicy) Validate() error {
	if err := shape(p); err != nil {
		return err
	}
	if p.Gate != "off" && p.Gate != "shadow" {
		return problem("unsupported_gate", "only off and shadow gates are supported", nil)
	}
	if !probability(p.Threshold) || p.Threshold == 0 {
		return invalid("facet threshold must be in (0,1]")
	}
	return nil
}
func (r ClassRule) Validate() error {
	if err := shape(r); err != nil {
		return err
	}
	for name, value := range map[string]string{"rule.id": r.ID, "rule.name": r.Name, "rule.why": r.Why} {
		if err := required(name, value); err != nil {
			return err
		}
	}
	if len(r.Contains) > 4096 {
		return invalid("rule contains exceeds 4096 bytes")
	}
	return nil
}

// Validate verifies the complete bundle, including its claimed content digest.
// For a newly constructed bundle, assign Digest(bundle) before validating it.
func (b PolicyBundle) Validate() error {
	if err := shape(b); err != nil {
		return err
	}
	if err := required("writer", b.Writer); err != nil {
		return err
	}
	if b.Revision == 0 {
		return invalid("revision must be positive")
	}
	if !utc(b.CreatedAt) {
		return invalid("created_at must be a nonzero UTC timestamp")
	}
	if len(b.Facets) != 2 {
		return invalid("facets must contain exactly kind and urgency")
	}
	for _, n := range []string{"kind", "urgency"} {
		p, ok := b.Facets[n]
		if !ok {
			return invalid("missing facet %s", n)
		}
		if err := p.Validate(); err != nil {
			return err
		}
	}
	for _, p := range []interface{ Validate() error }{b.Delivery.Module, b.Delivery.App, b.Delivery.Owner} {
		if err := p.Validate(); err != nil {
			return invalid("delivery: %v", err)
		}
	}
	for name, p := range b.Delivery.Named {
		if err := required("delivery name", name); err != nil {
			return err
		}
		if err := p.Validate(); err != nil {
			return invalid("named delivery %s: %v", name, err)
		}
	}
	if len(b.OwnerRules) > 256 {
		return invalid("at most 256 owner rules are allowed")
	}
	ids := map[string]bool{}
	for _, r := range b.OwnerRules {
		if err := r.Validate(); err != nil {
			return err
		}
		if ids[r.ID] {
			return invalid("duplicate owner rule id %q", r.ID)
		}
		ids[r.ID] = true
	}
	if err := toolNames(b.Floor); err != nil {
		return err
	}
	defaults := 0
	scopes := map[Scope]bool{}
	for _, entry := range b.Scopes {
		if err := entry.Scope.Validate(); err != nil {
			return err
		}
		if scopes[entry.Scope] {
			return invalid("duplicate scope")
		}
		scopes[entry.Scope] = true
		if entry.Scope.Kind == "default" {
			defaults++
			if entry.ValidUntil != nil {
				return invalid("default scope cannot expire")
			}
		}
		if entry.ValidUntil != nil && !utc(*entry.ValidUntil) {
			return invalid("valid_until must be UTC")
		}
		if err := entry.Snapshot.Validate(); err != nil {
			return err
		}
		if entry.Snapshot.Delivery != "" {
			if _, ok := b.Delivery.Named[entry.Snapshot.Delivery]; !ok {
				return invalid("snapshot refers to unknown named delivery")
			}
		}
	}
	if defaults != 1 {
		return invalid("exactly one default scope is required")
	}
	d, err := Digest(b)
	if err != nil {
		return err
	}
	if b.Digest != d {
		return problem("digest_mismatch", "policy digest does not match content", nil)
	}
	return nil
}
func (d Decision) Validate() error {
	if err := shape(d); err != nil {
		return err
	}
	if d.Sequence == 0 || !utc(d.CreatedAt) || !utc(d.ObservedAt) {
		return invalid("decision requires sequence and UTC timestamps")
	}
	for n, v := range map[string]string{"seat": d.Seat, "session": d.Session, "conversation_id": d.ConversationID, "subject.key": d.Subject.Key} {
		if err := required(n, v); err != nil {
			return err
		}
		if strings.Contains(v, "|") {
			return invalid("%s must not contain pipe", n)
		}
	}
	run := ""
	if d.RunID != nil {
		run = *d.RunID
		if run == "" || strings.Contains(run, "|") {
			return invalid("run_id must be nonempty without pipe")
		}
	}
	if d.Correlation == "run" && run == "" {
		return invalid("run correlation requires run_id")
	}
	if d.Correlation == "recovered" && run == "" && (d.SourceRunID == nil || *d.SourceRunID == "") {
		return invalid("recovered correlation needs source_run_id when run_id is null")
	}
	if d.ID != DecisionID(d.Seat, d.Session, d.ConversationID, run, d.Subject) {
		return invalid("decision id does not match subject")
	}
	if d.Subject.Kind == "message" && (d.MessageID == "" || d.MessageID != d.Subject.Key) {
		return invalid("message subject key must be message_id")
	}
	if d.Subject.Kind == "error" && d.Subject.Key != "error" {
		return invalid("error subject key must be error")
	}
	if d.Applied != nil {
		return invalid("shadow decisions cannot have applied effects")
	}
	if d.MustSurface && d.WouldDo.Action != "now" {
		return invalid("must_surface requires action now")
	}
	if len(d.MustSurfaceReasons) > 0 && !d.MustSurface {
		return invalid("must_surface reasons require must_surface")
	}
	for _, r := range d.MustSurfaceReasons {
		if !slices.Contains([]string{"owner_reply", "question", "approval", "failure", "critical"}, r) {
			return invalid("invalid must_surface reason")
		}
	}
	if d.Subject.Kind == "approval" || d.Subject.Kind == "error" {
		if !d.MustSurface {
			return invalid("approval and error subjects must surface")
		}
	}
	if !probability(d.Confidence) || d.Completeness == "aborted" && d.Confidence > 0.5 {
		return invalid("invalid decision confidence")
	}
	if utf8.RuneCountInString(d.Output.Excerpt) > 280 || d.Output.Chars < utf8.RuneCountInString(d.Output.Excerpt) || d.Output.ToolCalls < 0 || len(d.Output.SHA256) != 64 {
		return invalid("invalid output summary")
	}
	if _, err := hex.DecodeString(d.Output.SHA256); err != nil {
		return invalid("invalid output sha256")
	}
	seen := map[string]bool{}
	lowest := 1.0
	found := false
	active := false
	for _, f := range d.Classified {
		if seen[f.Facet] {
			return invalid("duplicate facet")
		}
		seen[f.Facet] = true
		if f.Gate.Gate != "off" && f.Gate.Gate != "shadow" {
			return problem("unsupported_gate", "shadow decisions require off or shadow facet gates", nil)
		}
		if f.Gate.Outcome != "record" {
			return invalid("shadow decision facets can only record")
		}
		if !probability(f.P) || !probability(f.Gate.Threshold) || f.Gate.Threshold == 0 {
			return invalid("invalid facet probability or threshold")
		}
		if err := validLabel(f.Facet, f.Label); err != nil {
			return err
		}
		for _, a := range f.Alts {
			if !probability(a.P) {
				return invalid("invalid alternative probability")
			}
			if err := validLabel(f.Facet, a.Label); err != nil {
				return err
			}
		}
		if f.Gate.Gate != "off" {
			active = true
			lowest = min(lowest, f.P)
			if f.Facet == d.GatingFacet {
				found = true
			}
		}
		if f.Label == "question" || f.Label == "failure" || f.Label == "critical" {
			if !d.MustSurface {
				return invalid("safety classification must surface")
			}
		}
	}
	if len(d.Classified) != 2 {
		return invalid("kind and urgency classifications required")
	}
	if found {
		expected := lowest
		if d.Completeness == "aborted" {
			expected = min(expected, 0.5)
		}
		if d.Confidence != expected {
			return invalid("confidence must equal lowest gating facet probability")
		}
		for _, f := range d.Classified {
			if f.Facet == d.GatingFacet && f.P != lowest {
				return invalid("gating_facet must identify a lowest-probability facet")
			}
		}
	} else if active || d.GatingFacet != "" {
		return invalid("gating_facet must identify an active facet")
	}
	if err := d.Context.Scope.Validate(); err != nil {
		return err
	}
	if !digestOK(d.Policy.Digest) {
		return invalid("invalid policy digest")
	}
	if d.Context.Stale != (d.Policy.Revision < d.Context.RequiredRevision) {
		return invalid("context.stale does not match applied revision")
	}
	return nil
}
func validLabel(facet, label string) error {
	values := []string{"result", "failure", "question", "progress", "notice"}
	if facet == "urgency" {
		values = []string{"low", "normal", "high", "critical"}
	}
	if !slices.Contains(values, label) {
		return invalid("invalid %s label %q", facet, label)
	}
	return nil
}
func (f FeedbackRequest) Validate() error {
	if f.Scope != "log-only" {
		return problem("scope_unsupported", "feedback supports only log-only scope", nil)
	}
	if err := shape(f); err != nil {
		return err
	}
	if err := required("client_request_id", f.ClientRequestID); err != nil {
		return err
	}
	if len(f.Comment) > 4096 || len(f.Reasons) > 32 || len(f.Corrected.Topic) > 256 {
		return problem("payload_too_large", "feedback is too large", nil)
	}
	return nil
}
func (f Feedback) Validate() error {
	if err := shape(f); err != nil {
		return err
	}
	if !utc(f.At) {
		return invalid("feedback at must be UTC")
	}
	for n, v := range map[string]string{"id": f.ID, "decision_id": f.DecisionID, "actor": f.Actor} {
		if err := required(n, v); err != nil {
			return err
		}
	}
	return (FeedbackRequest{ClientRequestID: f.ID, Verdict: f.Verdict, Reasons: f.Reasons, Corrected: f.Corrected, Comment: f.Comment, Scope: f.Scope}).Validate()
}
func (g Gap) Validate() error {
	if err := shape(g); err != nil {
		return err
	}
	if !utc(g.At) || g.ID == "" {
		return invalid("gap needs id and UTC timestamp")
	}
	return nil
}
func (d Denial) Validate() error {
	if err := shape(d); err != nil {
		return err
	}
	if !utc(d.At) || d.ID == "" || d.Tool == "" || d.Reason == "" {
		return invalid("denial needs id, tool, reason and UTC timestamp")
	}
	return nil
}
func (e Event) Validate() error {
	if err := shape(e); err != nil {
		return err
	}
	if !utc(e.At) {
		return invalid("event at must be UTC")
	}
	payloads := 0
	for _, ok := range []bool{e.Hello != nil, e.Decision != nil, e.Feedback != nil, e.Policy != nil, e.Denial != nil, e.Gap != nil, e.From != nil || e.To != nil || e.Reason != ""} {
		if ok {
			payloads++
		}
	}
	if payloads != 1 {
		return invalid("event requires exactly one payload")
	}
	switch e.Type {
	case "hello":
		if e.Hello == nil {
			return invalid("hello payload required")
		}
	case "decision.created":
		if e.Decision == nil {
			return invalid("decision payload required")
		}
		if e.Seq != e.Decision.Sequence {
			return invalid("decision sequence must equal event seq")
		}
		return e.Decision.Validate()
	case "feedback.recorded":
		if e.Feedback == nil {
			return invalid("feedback payload required")
		}
		return e.Feedback.Validate()
	case "policy.applied":
		if e.Policy == nil {
			return invalid("policy payload required")
		}
		return e.Policy.Validate()
	case "denial.recorded":
		if e.Denial == nil {
			return invalid("denial payload required")
		}
		return e.Denial.Validate()
	case "gap":
		if e.Gap != nil {
			return e.Gap.Validate()
		}
		if e.From == nil || e.To == nil || *e.From >= *e.To || e.Reason != "retention" {
			return invalid("retention gap requires ordered from/to cursors")
		}
	}
	return nil
}
func (a Ack) Validate() error {
	if err := shape(a); err != nil {
		return err
	}
	if a.AppliedRevision == 0 || !digestOK(a.AppliedDigest) || !utc(a.AppliedAt) || a.Effects.Scopes < 1 || a.Effects.RestrictedScopes < 0 || a.Effects.RestrictedScopes > a.Effects.Scopes {
		return invalid("invalid policy acknowledgement")
	}
	return nil
}
func (r ReplayRequest) Validate() error {
	if err := shape(r); err != nil {
		return err
	}
	if r.Base.Revision == 0 || !digestOK(r.Base.Digest) {
		return invalid("invalid replay base")
	}
	if r.Limit < 0 || r.Limit > 1000 {
		return invalid("replay limit must be 1..1000 or omitted")
	}
	return validateOps(r.Ops)
}
func (c Candidate) Validate() error {
	if err := shape(c); err != nil {
		return err
	}
	if c.ID == "" || c.Revision == 0 || len(c.Comment) > 4096 {
		return invalid("invalid candidate identity or comment")
	}
	return (ReplayRequest{Base: c.Base, Ops: c.Ops}).Validate()
}
func (r ReplayReport) Validate() error {
	if err := shape(r); err != nil {
		return err
	}
	if r.ID == "" || r.Base.Revision == 0 || !digestOK(r.Base.Digest) || !digestOK(r.CandidateDigest) || !digestOK(r.AfterDigest) {
		return invalid("invalid replay identity or digests")
	}
	w := r.Window
	if w.Requested < 1 || w.Requested > 1000 || w.Considered < 0 || w.Considered > w.Requested || w.Replayable < 0 || w.Replayable > w.Considered {
		return invalid("invalid replay window")
	}
	omitted := 0
	for _, o := range w.NotReplayable {
		if o.Count < 1 || o.Reason == "" {
			return invalid("invalid replay omission")
		}
		omitted += o.Count
	}
	if omitted+w.Replayable != w.Considered {
		return invalid("replay coverage counts do not reconcile")
	}
	if r.Outcomes.Changed < 0 || r.Outcomes.Unchanged < 0 || r.Outcomes.Changed+r.Outcomes.Unchanged != w.Replayable {
		return invalid("replay outcomes do not reconcile")
	}
	if !probability(r.Confidence.MeanBefore) || !probability(r.Confidence.MeanAfter) || r.MustSurfaceViolations < 0 || r.BaselineDrift.Mismatches < 0 || r.BaselineDrift.Mismatches > w.Replayable {
		return invalid("invalid replay metrics")
	}
	a := r.FeedbackAgreement
	if a.Fixed < 0 || a.Broke < 0 || a.StillWrong < 0 || a.StillRight < 0 || a.WithFeedback != a.Fixed+a.Broke+a.StillWrong+a.StillRight || a.WithFeedback > w.Replayable {
		return invalid("feedback agreement counts do not reconcile")
	}
	d, err := Digest(r)
	if err != nil {
		return err
	}
	if d != r.Digest {
		return problem("digest_mismatch", "replay digest does not match report", nil)
	}
	return nil
}
func (a Approval) Validate() error {
	if err := shape(a); err != nil {
		return err
	}
	if a.ID == "" || a.CandidateID == "" || a.CandidateRevision == 0 || a.ReplayID == "" || a.CardID == "" || !utc(a.CreatedAt) || a.Base.Revision == 0 {
		return invalid("invalid approval identity")
	}
	for _, d := range []string{a.CandidateDigest, a.Base.Digest, a.ReplayDigest, a.AfterDigest} {
		if !digestOK(d) {
			return invalid("invalid approval digest")
		}
	}
	if a.State == "applied" && (a.AppliedRevision == nil || *a.AppliedRevision <= a.Base.Revision) {
		return invalid("applied approval requires a later applied_revision")
	}
	return nil
}

// StatusCode maps a contract error to its transport status without importing HTTP.
func (e Error) StatusCode() int {
	switch e.Code {
	case "invalid_request":
		return 400
	case "unauthorized":
		return 401
	case "not_found":
		return 404
	case "stale_revision", "writer_mismatch", "digest_mismatch":
		return 409
	case "base_unavailable":
		return 410
	case "payload_too_large":
		return 413
	case "unsupported_gate", "scope_unsupported":
		return 422
	case "unavailable":
		return 503
	default:
		return 500
	}
}

func (p PolicyEffective) Validate() error {
	if err := shape(p); err != nil {
		return err
	}
	if err := p.Scope.Validate(); err != nil {
		return err
	}
	for _, t := range p.Tools {
		if t.Name == "" {
			return invalid("effective tool requires name")
		}
		if t.Floor && !t.Allowed {
			return invalid("floor tools must be allowed")
		}
		if t.Status == "denied-on-ask" && !p.Session.AskGated {
			return invalid("denied-on-ask requires an ask-gated session")
		}
		if t.Transport == "mcp-proxy" && t.Status != "enforced" {
			return invalid("proxy tools must report enforced")
		}
	}
	return nil
}
func (p PolicySync) Validate() error {
	if err := shape(p); err != nil {
		return err
	}
	hosts := map[string]bool{}
	for _, h := range p.Hosts {
		if h.Host == "" || hosts[h.Host] {
			return invalid("sync hosts must be nonempty and unique")
		}
		hosts[h.Host] = true
		if h.State == "in_sync" && h.SavedRevision != h.AppliedRevision {
			return invalid("in_sync revisions must match")
		}
	}
	return nil
}
func (p PolicyState) Validate() error {
	if err := shape(p); err != nil {
		return err
	}
	if err := p.Bundle.Validate(); err != nil {
		return err
	}
	if p.Writer != p.Bundle.Writer || p.AppliedRevision != p.Bundle.Revision || p.AppliedDigest != p.Bundle.Digest || !utc(p.AppliedAt) {
		return invalid("applied state must describe its bundle")
	}
	return nil
}
func (p Decisions) Validate() error {
	if err := shape(p); err != nil {
		return err
	}
	for _, d := range p.Decisions {
		if err := d.Decision.Validate(); err != nil {
			return err
		}
		if d.Sequence > p.Head || d.FeedbackCount < 0 {
			return invalid("invalid decision list metadata")
		}
	}
	return nil
}
func (e Error) Validate() error {
	if err := shape(e); err != nil {
		return err
	}
	return required("error message", e.Message)
}
