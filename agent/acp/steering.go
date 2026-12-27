package acp

import (
	"context"
	"encoding/json"
	"sync/atomic"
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

// Turn identifies one turn of a session: one call of Agent.Prompt. Prompt
// finds its own with TurnOf(ctx); a Steerer is told which turn a steer is
// for. Turns compare with ==, and two calls of Agent.Prompt never have
// equal turns in one process, whatever their session, connection or
// attachment (a session closed and resumed, or loaded again, gets new
// turns). The zero Turn is no turn.
type Turn struct {
	session string
	seq     uint64 // from turnSeq: unique in the process
}

// turnSeq numbers every turn the process starts.
var turnSeq atomic.Uint64

func newTurn(session string) Turn { return Turn{session: session, seq: turnSeq.Add(1)} }

// IsZero reports whether t is no turn.
func (t Turn) IsZero() bool { return t.seq == 0 }

type turnKey struct{}

// TurnOf returns the turn whose Agent.Prompt context ctx is (or is derived
// from).
func TurnOf(ctx context.Context) (Turn, bool) {
	t, ok := ctx.Value(turnKey{}).(Turn)
	return t, ok && !t.IsZero()
}

// Steerer serves _session/steering, advertised as _meta.steering.supported.
//
// A steer is for the turn that was running when it arrived, in wire order
// with session/prompt and session/cancel. Server answers
// SteeringPromptRequired itself when there was none, or when that turn has
// ended (or was cancelled) by the time the agent would be called. Otherwise
// it calls Steer with that turn: the agent must give the input to that turn
// only, never to a later one, and answer SteeringInjected only once that
// turn has taken it. ctx ends when the turn ends; a steer the turn has not
// taken by then answers SteeringPromptRequired. Injected input must reach
// the turn's model, and the agent reports it, as it does a prompt, with a
// user_message_chunk once the turn has taken it.
type Steerer interface {
	Steer(ctx context.Context, s *Session, turn Turn, req SteeringRequest) (SteeringResponse, error)
}

type steerKey struct{}

// steerAdmission is the turn a steer was admitted for.
type steerAdmission struct {
	turn    Turn
	turnCtx context.Context
}

// admitSteer records the running turn for a steer read off the wire.
func (s *Session) admitSteer() steerAdmission {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.turn == nil || s.cancel || s.closed {
		return steerAdmission{}
	}
	return steerAdmission{turn: s.cur, turnCtx: s.curCtx}
}

// stillRunning reports whether turn is the session's running turn, not
// cancelled.
func (s *Session) stillRunning(turn Turn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.turn != nil && !s.cancel && !s.closed && s.cur == turn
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
	adm, admitted := ctx.Value(steerKey{}).(steerAdmission)
	if !admitted {
		// The session was attached after the request was read (a load or
		// resume answered meanwhile): no turn of it was running then.
		return SteeringResponse{Outcome: SteeringPromptRequired}, nil
	}
	if adm.turn.IsZero() || !s.stillRunning(adm.turn) {
		return SteeringResponse{Outcome: SteeringPromptRequired}, nil
	}
	// The agent's call ends with the turn it is for, so a steer cannot
	// outlive its turn waiting to be taken.
	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(adm.turnCtx, cancel)()
	resp, err := st.Steer(callCtx, s, adm.turn, req)
	if err != nil {
		return nil, err
	}
	switch resp.Outcome {
	case SteeringInjected, SteeringPromptRequired:
		return resp, nil
	}
	return nil, NewError(CodeInternalError, "agent answered steering with outcome "+resp.Outcome)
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
