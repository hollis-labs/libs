package pipelinetest_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/hollis-labs/libs/agent/pipeline"
	"github.com/hollis-labs/libs/agent/pipeline/pipelinetest"
)

// This isolated fake verifies that the exported suite can be adopted without
// private implementation hooks beyond its documented retention hook.
type memory struct {
	mu        sync.Mutex
	policy    *pipeline.PolicyBundle
	events    []pipeline.Event
	decisions map[string]pipeline.Decision
	feedback  map[string]pipeline.Feedback
	head      uint64
	oldest    uint64
}

func fresh(*testing.T) pipelinetest.Backend {
	return &memory{decisions: map[string]pipeline.Decision{}, feedback: map[string]pipeline.Feedback{}}
}
func (m *memory) append(e pipeline.Event) uint64 {
	m.head++
	e.Schema = pipeline.EventSchema
	e.Seq = m.head
	e.At = pipelinetest.Now()
	m.events = append(m.events, e)
	return m.head
}
func (m *memory) InstallPolicy(_ context.Context, b pipeline.PolicyBundle, adopt bool) (pipeline.Ack, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	replayed, err := pipeline.CheckReplacement(m.policy, b, adopt)
	if err != nil {
		return pipeline.Ack{}, err
	}
	ack := pipeline.Ack{Schema: pipeline.AckSchema, AppliedRevision: b.Revision, AppliedDigest: b.Digest, AppliedAt: pipelinetest.Now(), Replayed: replayed, Effects: pipeline.AckEffects{Mode: b.Mode, Scopes: len(b.Scopes)}}
	if !replayed {
		m.policy = &b
		m.append(pipeline.Event{Type: "policy.applied", Policy: &ack})
	}
	return ack, nil
}
func (m *memory) CurrentPolicy(context.Context) (pipeline.PolicyBundle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.policy == nil {
		return pipeline.PolicyBundle{}, fmt.Errorf("no policy")
	}
	return *m.policy, nil
}
func (m *memory) Observe(_ context.Context, d pipeline.Decision) (pipeline.Decision, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.decisions[d.ID]; ok {
		return existing, false, nil
	}
	d.Sequence = m.head + 1
	if err := d.Validate(); err != nil {
		return pipeline.Decision{}, false, err
	}
	m.decisions[d.ID] = d
	m.append(pipeline.Event{Type: "decision.created", Decision: &d})
	return d, true, nil
}
func (m *memory) Decisions(context.Context) (pipeline.Decisions, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := pipeline.Decisions{Schema: pipeline.DecisionsSchema, Head: m.head, Decisions: []pipeline.DecisionSummary{}}
	for _, d := range m.decisions {
		out.Decisions = append(out.Decisions, pipeline.DecisionSummary{Decision: d})
	}
	return out, nil
}
func (m *memory) Events(_ context.Context, after uint64) ([]pipeline.Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []pipeline.Event{}
	if m.oldest > 0 && after < m.oldest {
		from, to := after, m.oldest
		out = append(out, pipeline.Event{Schema: pipeline.EventSchema, Seq: to, Type: "gap", At: pipelinetest.Now(), From: &from, To: &to, Reason: "retention"})
	}
	for _, e := range m.events {
		if e.Seq > after && e.Seq >= m.oldest {
			out = append(out, e)
		}
	}
	return out, nil
}
func (m *memory) RecordFeedback(_ context.Context, id string, r pipeline.FeedbackRequest) (pipeline.Feedback, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := r.Validate(); err != nil {
		return pipeline.Feedback{}, err
	}
	key := id + "/" + r.ClientRequestID
	if f, ok := m.feedback[key]; ok {
		f.Replayed = true
		return f, nil
	}
	f := pipeline.Feedback{Schema: pipeline.FeedbackSchema, ID: fmt.Sprintf("fb_%d", m.head+1), DecisionID: id, At: pipelinetest.Now(), Actor: "owner", Verdict: r.Verdict, Reasons: r.Reasons, Corrected: r.Corrected, Comment: r.Comment, Scope: r.Scope}
	m.feedback[key] = f
	m.append(pipeline.Event{Type: "feedback.recorded", Feedback: &f})
	return f, nil
}
func (m *memory) RetainEventsFrom(_ context.Context, seq uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.oldest = seq
	return nil
}
func TestAdapterConformance(t *testing.T) { pipelinetest.Run(t, fresh) }
