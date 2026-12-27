package acp_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	acp "github.com/hollis-labs/libs/agent/acp"
	"github.com/hollis-labs/libs/agent/acp/acptest"
)

// steerAgent's turn waits for steering input or a cancel. A steered turn
// answers "steered: <input>".
type steerAgent struct {
	mu     sync.Mutex
	inbox  map[string]chan string // running turns by session
	steers int                    // Steer calls
	n      int
}

func newSteerAgent() *steerAgent { return &steerAgent{inbox: map[string]chan string{}} }

func (a *steerAgent) NewSession(context.Context, acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.n++
	return acp.NewSessionResponse{SessionID: "s" + string(rune('0'+a.n))}, nil
}

func (a *steerAgent) Prompt(ctx context.Context, s *acp.Session, req acp.PromptRequest) (acp.PromptResponse, error) {
	in := make(chan string, 1)
	a.mu.Lock()
	a.inbox[s.ID()] = in
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.inbox, s.ID())
		a.mu.Unlock()
	}()
	if err := s.Update(ctx, acp.AgentThought("working")); err != nil {
		return acp.PromptResponse{}, err
	}
	select {
	case text := <-in:
		if err := s.Update(ctx, acp.AgentText("steered: "+text)); err != nil {
			return acp.PromptResponse{}, err
		}
		return acp.PromptResponse{StopReason: acp.StopEndTurn}, nil
	case <-ctx.Done():
		return acp.PromptResponse{StopReason: acp.StopCancelled}, nil
	}
}

func (a *steerAgent) Steer(ctx context.Context, s *acp.Session, req acp.SteeringRequest) (acp.SteeringResponse, error) {
	a.mu.Lock()
	a.steers++
	in := a.inbox[s.ID()]
	a.mu.Unlock()
	if in == nil {
		return acp.SteeringResponse{Outcome: acp.SteeringPromptRequired}, nil
	}
	if err := s.Update(ctx, acp.UserText(acp.PromptText(req.Prompt))); err != nil {
		return acp.SteeringResponse{}, err
	}
	select {
	case in <- acp.PromptText(req.Prompt):
		return acp.SteeringResponse{Outcome: acp.SteeringInjected}, nil
	default:
		return acp.SteeringResponse{Outcome: acp.SteeringPromptRequired}, nil
	}
}

func (a *steerAgent) calls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.steers
}

func steerConn(t *testing.T, a acp.Agent, opts acp.ServerOptions) (*acp.ClientConn, *client, acp.InitializeResponse, string) {
	t.Helper()
	h := &client{}
	c := pipe(t, acp.NewServer(a, opts), h, acp.ConnOptions{})
	cx := ctx(t)
	init, err := c.Initialize(cx, acp.InitializeRequest{})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := c.NewSession(cx, acp.NewSessionRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return c, h, init, sess.SessionID
}

func TestSteeringAdvertisedAtTopLevel(t *testing.T) {
	opts := acp.ServerOptions{InitializeMeta: acp.Meta{"vendor": json.RawMessage(`{"x":1}`)}}
	c, _, init, _ := steerConn(t, newSteerAgent(), opts)
	var sup acp.SteeringSupport
	if ok, err := init.Meta.Get(acp.MetaSteering, &sup); !ok || err != nil || !sup.Supported {
		t.Fatalf("initialize _meta.steering = %+v (%v, %v), want supported", sup, ok, err)
	}
	if string(init.Meta["vendor"]) != `{"x":1}` {
		t.Errorf("InitializeMeta not carried: %s", init.Meta["vendor"])
	}
	if _, ok := init.AgentCapabilities.Meta[acp.MetaSteering]; ok {
		t.Error("steering advertised under agentCapabilities._meta; want the top level only")
	}
	// The option map itself is not written to.
	if _, ok := opts.InitializeMeta[acp.MetaSteering]; ok {
		t.Error("Server wrote into ServerOptions.InitializeMeta")
	}
	_ = c

	// An agent that is not a Steerer advertises nothing and does not serve it.
	c2, _, init2, id2 := steerConn(t, &acptest.EchoAgent{Dir: t.TempDir()}, acp.ServerOptions{})
	if _, ok := init2.Meta[acp.MetaSteering]; ok {
		t.Errorf("non-Steerer advertised steering: %s", init2.Meta)
	}
	if _, err := c2.Steer(ctx(t), id2, []acp.ContentBlock{acp.TextBlock("x")}); !isCode(err, acp.CodeMethodNotFound) {
		t.Errorf("steering a non-Steerer = %v, want -32601", err)
	}
}

func TestSteeringIdleIsPromptRequired(t *testing.T) {
	a := newSteerAgent()
	c, _, _, id := steerConn(t, a, acp.ServerOptions{})
	resp, err := c.Steer(ctx(t), id, []acp.ContentBlock{acp.TextBlock("hello")})
	if err != nil || resp.Outcome != acp.SteeringPromptRequired {
		t.Fatalf("idle steer = %+v, %v; want promptRequired", resp, err)
	}
	if a.calls() != 0 {
		t.Errorf("Steer called %d times for an idle session; Server answers that itself", a.calls())
	}
}

func TestSteeringUnknownSessionAndBadParams(t *testing.T) {
	c, _, _, id := steerConn(t, newSteerAgent(), acp.ServerOptions{})
	cx := ctx(t)
	if _, err := c.Steer(cx, "nope", []acp.ContentBlock{acp.TextBlock("x")}); !isCode(err, acp.CodeResourceNotFound) {
		t.Errorf("unknown session = %v, want -32002", err)
	}
	if _, err := c.Steer(cx, id, nil); !isCode(err, acp.CodeInvalidParams) {
		t.Errorf("empty prompt = %v, want -32602", err)
	}
	var resp acp.SteeringResponse
	if err := c.Conn().Call(cx, acp.MethodSessionSteering, map[string]any{"prompt": []any{}}, &resp); !isCode(err, acp.CodeInvalidParams) {
		t.Errorf("missing sessionId = %v, want -32602", err)
	}
}

func TestSteeringInjectsIntoRunningTurn(t *testing.T) {
	c, h, _, id := steerConn(t, newSteerAgent(), acp.ServerOptions{})
	cx := ctx(t)
	p, err := c.Conn().Send(acp.MethodSessionPrompt, acp.PromptRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock("go")}})
	if err != nil {
		t.Fatal(err)
	}
	waitTurn(h)
	steer, err := c.Steer(cx, id, []acp.ContentBlock{acp.TextBlock("turn left")})
	if err != nil || steer.Outcome != acp.SteeringInjected {
		t.Fatalf("steer during turn = %+v, %v; want injected", steer, err)
	}
	var resp acp.PromptResponse
	if err := p.Wait(cx, &resp); err != nil || resp.StopReason != acp.StopEndTurn {
		t.Fatalf("turn = %+v, %v", resp, err)
	}
	var user, agent []string
	for _, n := range h.take() {
		switch n.Update.Kind {
		case acp.UpdateUserMessageChunk:
			user = append(user, n.Update.Content.Text)
		case acp.UpdateAgentMessageChunk:
			agent = append(agent, n.Update.Content.Text)
		}
	}
	if len(user) != 1 || user[0] != "turn left" || len(agent) != 1 || agent[0] != "steered: turn left" {
		t.Errorf("updates: user %q, agent %q", user, agent)
	}
	// The turn is over: the next steer is a prompt.
	if steer, err := c.Steer(cx, id, []acp.ContentBlock{acp.TextBlock("again")}); err != nil || steer.Outcome != acp.SteeringPromptRequired {
		t.Errorf("steer after the turn = %+v, %v; want promptRequired", steer, err)
	}
}

// A steer racing session/cancel gets one of the two outcomes, never an error
// or a hang, and the turn answers "cancelled". Run with -count=50 -race.
func TestSteeringRacesCancel(t *testing.T) {
	for i := 0; i < 20; i++ {
		c, h, _, id := steerConn(t, newSteerAgent(), acp.ServerOptions{})
		cx := ctx(t)
		p, err := c.Conn().Send(acp.MethodSessionPrompt, acp.PromptRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock("go")}})
		if err != nil {
			t.Fatal(err)
		}
		waitTurn(h)
		var wg sync.WaitGroup
		var steer acp.SteeringResponse
		var steerErr error
		wg.Go(func() { steer, steerErr = c.Steer(cx, id, []acp.ContentBlock{acp.TextBlock("x")}) })
		if err := c.Cancel(cx, id); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if steerErr != nil || (steer.Outcome != acp.SteeringInjected && steer.Outcome != acp.SteeringPromptRequired) {
			t.Fatalf("steer racing cancel = %+v, %v", steer, steerErr)
		}
		var resp acp.PromptResponse
		wc, cancel := context.WithTimeout(cx, 5*time.Second)
		err = p.Wait(wc, &resp)
		cancel()
		// The steer may have ended the turn first; otherwise the cancel did.
		if err != nil || (resp.StopReason != acp.StopCancelled && resp.StopReason != acp.StopEndTurn) {
			t.Fatalf("turn = %+v, %v", resp, err)
		}
		if steer.Outcome == acp.SteeringPromptRequired && resp.StopReason != acp.StopCancelled {
			t.Fatalf("promptRequired but the turn ended %s", resp.StopReason)
		}
	}
}

// An agent's outcome outside the two defined ones is an internal error.
type badSteer struct{ *steerAgent }

func (b badSteer) Steer(context.Context, *acp.Session, acp.SteeringRequest) (acp.SteeringResponse, error) {
	return acp.SteeringResponse{Outcome: "queued"}, nil
}

func TestSteeringRejectsUnknownOutcome(t *testing.T) {
	c, h, _, id := steerConn(t, badSteer{newSteerAgent()}, acp.ServerOptions{})
	cx := ctx(t)
	if _, err := c.Conn().Send(acp.MethodSessionPrompt, acp.PromptRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock("go")}}); err != nil {
		t.Fatal(err)
	}
	waitTurn(h)
	if _, err := c.Steer(cx, id, []acp.ContentBlock{acp.TextBlock("x")}); !isCode(err, acp.CodeInternalError) {
		t.Errorf("unknown outcome = %v, want -32603", err)
	}
	_ = c.Cancel(cx, id)
}

func TestSteeringRequestWireShape(t *testing.T) {
	raw := `{"sessionId":"s1","prompt":[{"type":"text","text":"hi"}],"_meta":{"steering":{"idleBehavior":"promptRequired"}}}`
	var req acp.SteeringRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatal(err)
	}
	if req.SessionID != "s1" || acp.PromptText(req.Prompt) != "hi" || req.Options().IdleBehavior != acp.SteeringPromptRequired {
		t.Errorf("decoded %+v, options %+v", req, req.Options())
	}
	out, _ := json.Marshal(acp.SteeringResponse{Outcome: acp.SteeringInjected})
	if string(out) != `{"outcome":"injected"}` {
		t.Errorf("response = %s", out)
	}
}
