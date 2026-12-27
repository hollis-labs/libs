package acp

import (
	"context"
	"encoding/json"
)

// Steering is the mid-turn input extension ACP clients such as Tether use to
// add a message to a turn that is already running, as they do with
// claude-agent-acp and codex-acp:
//
//   - The agent advertises it at the top level of the initialize result,
//     {"_meta":{"steering":{"supported":true}}} (not under agentCapabilities).
//   - The client sends the request _session/steering with the session, the
//     input as content blocks, and _meta.steering.idleBehavior
//     "promptRequired".
//   - The agent answers {"outcome":"injected"} when a turn was running and
//     took the input, or {"outcome":"promptRequired"} when no turn was
//     running, so the client sends the input as session/prompt instead. An
//     unknown session is error -32002.
//
// Server serves it for an Agent that implements Steerer.
const (
	MethodSessionSteering = "_session/steering"
	// MetaSteering is the initialize result's _meta key, and the request's.
	MetaSteering = "steering"

	SteeringInjected       = "injected"
	SteeringPromptRequired = "promptRequired"
)

// SteeringSupport is the initialize result's _meta.steering.
type SteeringSupport struct {
	Supported bool `json:"supported"`
}

// SteeringOptions is a _session/steering request's _meta.steering.
// IdleBehavior says what the client wants when no turn is running; the one
// value defined is SteeringPromptRequired.
type SteeringOptions struct {
	IdleBehavior string `json:"idleBehavior,omitempty"`
}

// SteeringRequest is the params of _session/steering.
type SteeringRequest struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
	Meta      Meta           `json:"_meta,omitempty"`
}

// Options returns the request's _meta.steering, zero when absent.
func (r SteeringRequest) Options() SteeringOptions {
	var o SteeringOptions
	_, _ = r.Meta.Get(MetaSteering, &o)
	return o
}

// SteeringResponse is the answer to _session/steering. Outcome is
// SteeringInjected or SteeringPromptRequired.
type SteeringResponse struct {
	Outcome string `json:"outcome"`
	Meta    Meta   `json:"_meta,omitempty"`
}

// Steerer serves _session/steering, advertised as _meta.steering.supported.
// Server calls Steer only while the session's turn runs (Agent.Prompt has
// been called and has not returned); otherwise it answers
// SteeringPromptRequired itself. Steer answers SteeringInjected when the
// running turn took the input, and SteeringPromptRequired when the turn
// could no longer take it (it was ending). Injected input must reach the
// turn's model, and the agent reports it, as it does a prompt, with a
// user_message_chunk when the turn takes it.
type Steerer interface {
	Steer(ctx context.Context, s *Session, req SteeringRequest) (SteeringResponse, error)
}

// steer serves _session/steering for a Steerer.
func (ac *agentConn) steer(ctx context.Context, st Steerer, params json.RawMessage) (any, error) {
	req, err := decode[SteeringRequest](params)
	if err != nil {
		return nil, err
	}
	if req.SessionID == "" {
		return nil, ErrInvalidParams("missing sessionId")
	}
	s, err := ac.session(req.SessionID)
	if err != nil {
		return nil, err
	}
	if len(req.Prompt) == 0 {
		return nil, ErrInvalidParams("empty prompt")
	}
	if !s.running() {
		return SteeringResponse{Outcome: SteeringPromptRequired}, nil
	}
	resp, err := st.Steer(ctx, s, req)
	if err != nil {
		return nil, err
	}
	switch resp.Outcome {
	case SteeringInjected, SteeringPromptRequired:
		return resp, nil
	}
	return nil, NewError(CodeInternalError, "agent answered steering with outcome "+resp.Outcome)
}

// running reports whether a turn is running: Agent.Prompt was called and has
// not returned, and the turn was not cancelled.
func (s *Session) running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.turn != nil && !s.cancel && !s.closed
}

// Steer sends _session/steering (idleBehavior promptRequired) and returns
// the agent's answer.
func (c *ClientConn) Steer(ctx context.Context, sessionID string, prompt []ContentBlock) (SteeringResponse, error) {
	req := SteeringRequest{SessionID: sessionID, Prompt: prompt}
	if err := req.Meta.Set(MetaSteering, SteeringOptions{IdleBehavior: SteeringPromptRequired}); err != nil {
		return SteeringResponse{}, err
	}
	var resp SteeringResponse
	err := c.conn.Call(ctx, MethodSessionSteering, req, &resp)
	return resp, err
}
