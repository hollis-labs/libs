package acp_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	acp "github.com/hollis-labs/libs/agent/acp"
	"github.com/hollis-labs/libs/agent/acp/acptest"
)

// steerAgent's turn waits for steering input or a cancel. A steered turn
// answers "steered: <input>". Its inbox is per turn (acp.TurnOf), so input
// can only reach the turn it was for.
type steerAgent struct {
	mu     sync.Mutex
	inbox  map[acp.Turn]chan string // running turns
	steers int                      // Steer calls
	n      int
}

func newSteerAgent() *steerAgent { return &steerAgent{inbox: map[acp.Turn]chan string{}} }

func (a *steerAgent) NewSession(context.Context, acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.n++
	return acp.NewSessionResponse{SessionID: "s" + string(rune('0'+a.n))}, nil
}

func (a *steerAgent) Prompt(ctx context.Context, s *acp.Session, req acp.PromptRequest) (acp.PromptResponse, error) {
	turn, ok := acp.TurnOf(ctx)
	if !ok {
		return acp.PromptResponse{}, errors.New("prompt context has no turn")
	}
	in := make(chan string)
	a.mu.Lock()
	a.inbox[turn] = in
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.inbox, turn)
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

// Steer hands the input to its turn only, and reports it once the turn has
// taken it.
func (a *steerAgent) Steer(ctx context.Context, s *acp.Session, turn acp.Turn, req acp.SteeringRequest) (acp.SteeringResponse, error) {
	a.mu.Lock()
	a.steers++
	in := a.inbox[turn]
	a.mu.Unlock()
	if in == nil {
		return acp.SteeringResponse{Outcome: acp.SteeringPromptRequired}, nil
	}
	text := acp.PromptText(req.Prompt)
	select {
	case in <- text:
	case <-ctx.Done():
		return acp.SteeringResponse{Outcome: acp.SteeringPromptRequired}, nil
	}
	if err := s.Update(context.WithoutCancel(ctx), acp.UserText(text)); err != nil {
		return acp.SteeringResponse{}, err
	}
	return acp.SteeringResponse{Outcome: acp.SteeringInjected}, nil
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

func (b badSteer) Steer(context.Context, *acp.Session, acp.Turn, acp.SteeringRequest) (acp.SteeringResponse, error) {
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

// barrierSteer stops each Steer call at its entry until released, and gives
// the input to the turn the call is for even when that turn is over: the
// server must not let it reach another turn.
type barrierSteer struct {
	*steerAgent
	entered chan acp.Turn
	proceed chan struct{}
}

func (b *barrierSteer) Steer(ctx context.Context, s *acp.Session, turn acp.Turn, req acp.SteeringRequest) (acp.SteeringResponse, error) {
	b.entered <- turn
	<-b.proceed
	// Ignore ctx on purpose: deliver if the turn still has an inbox.
	return b.steerAgent.Steer(context.WithoutCancel(ctx), s, turn, req)
}

// A steer held across session/cancel of its turn and the next prompt
// answers promptRequired, and the next turn gets nothing from it
// (reviewer finding on f5996781). Deterministic: the agent's Steer is held
// at its entry while turn A is cancelled and turn B starts.
func TestSteeringHeldAcrossCancelReachesNoLaterTurn(t *testing.T) {
	a := &barrierSteer{steerAgent: newSteerAgent(), entered: make(chan acp.Turn, 1), proceed: make(chan struct{})}
	c, h, _, id := steerConn(t, a, acp.ServerOptions{})
	cx := ctx(t)
	prompt := func(text string) *acp.Pending {
		p, err := c.Conn().Send(acp.MethodSessionPrompt, acp.PromptRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock(text)}})
		if err != nil {
			t.Fatal(err)
		}
		waitTurn(h)
		return p
	}
	first := prompt("turn A")
	req := acp.SteeringRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock("for A only")}}
	steer, err := c.Conn().Send(acp.MethodSessionSteering, req)
	if err != nil {
		t.Fatal(err)
	}
	var turnA acp.Turn
	select {
	case turnA = <-a.entered:
	case <-cx.Done():
		t.Fatal(cx.Err())
	}
	if err := c.Cancel(cx, id); err != nil {
		t.Fatal(err)
	}
	var resp acp.PromptResponse
	if err := first.Wait(cx, &resp); err != nil || resp.StopReason != acp.StopCancelled {
		t.Fatalf("turn A = %+v, %v", resp, err)
	}
	second := prompt("turn B")
	close(a.proceed)
	var out acp.SteeringResponse
	if err := steer.Wait(cx, &out); err != nil || out.Outcome != acp.SteeringPromptRequired {
		t.Fatalf("steer held across A's cancel = %+v, %v; want promptRequired", out, err)
	}
	// B is still waiting for input of its own: steer it, and it answers
	// with that, not with A's.
	if r, err := c.Steer(cx, id, []acp.ContentBlock{acp.TextBlock("for B")}); err != nil || r.Outcome != acp.SteeringInjected {
		t.Fatalf("steer for B = %+v, %v", r, err)
	}
	if turnB := <-a.entered; turnB == turnA || turnB.IsZero() {
		t.Errorf("B's steer was given turn %v, A's was %v", turnB, turnA)
	}
	if err := second.Wait(cx, &resp); err != nil || resp.StopReason != acp.StopEndTurn {
		t.Fatalf("turn B = %+v, %v", resp, err)
	}
	var texts []string
	for _, n := range h.take() {
		if n.Update.Kind == acp.UpdateAgentMessageChunk || n.Update.Kind == acp.UpdateUserMessageChunk {
			texts = append(texts, n.Update.Kind+":"+n.Update.Content.Text)
		}
	}
	for _, text := range texts {
		if strings.Contains(text, "for A only") {
			t.Errorf("A's steer reached the stream: %q", texts)
		}
	}
	if !slices.Contains(texts, "agent_message_chunk:steered: for B") {
		t.Errorf("turn B's answer: %q", texts)
	}
}

// A steer read after session/cancel, in wire order, is for no turn.
func TestSteeringAfterCancelInWireOrder(t *testing.T) {
	a := newSteerAgent()
	c, h, _, id := steerConn(t, a, acp.ServerOptions{})
	cx := ctx(t)
	p, err := c.Conn().Send(acp.MethodSessionPrompt, acp.PromptRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock("go")}})
	if err != nil {
		t.Fatal(err)
	}
	waitTurn(h)
	if err := c.Cancel(cx, id); err != nil {
		t.Fatal(err)
	}
	if r, err := c.Steer(cx, id, []acp.ContentBlock{acp.TextBlock("late")}); err != nil || r.Outcome != acp.SteeringPromptRequired {
		t.Fatalf("steer after cancel = %+v, %v", r, err)
	}
	var resp acp.PromptResponse
	if err := p.Wait(cx, &resp); err != nil || resp.StopReason != acp.StopCancelled {
		t.Fatalf("turn = %+v, %v", resp, err)
	}
	if a.calls() != 0 {
		t.Errorf("Steer called %d times for a cancelled turn", a.calls())
	}
}

// resumeSteer is barrierSteer for a session that is closed and resumed: its
// turn A can be cancelled or finish on its own (finish), and every Prompt
// reports its turn.
type resumeSteer struct {
	*barrierSteer
	turns  chan acp.Turn
	finish chan struct{}
}

func (r *resumeSteer) CloseSession(context.Context, *acp.Session) error { return nil }

func (r *resumeSteer) ResumeSession(context.Context, *acp.Session, acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	return acp.ResumeSessionResponse{}, nil
}

func (r *resumeSteer) Prompt(ctx context.Context, s *acp.Session, req acp.PromptRequest) (acp.PromptResponse, error) {
	turn, _ := acp.TurnOf(ctx)
	r.turns <- turn
	if acp.PromptText(req.Prompt) == "turn A (finishes)" {
		select {
		case <-r.finish:
			return acp.PromptResponse{StopReason: acp.StopEndTurn}, nil
		case <-ctx.Done():
			return acp.PromptResponse{StopReason: acp.StopCancelled}, nil
		}
	}
	return r.barrierSteer.Prompt(ctx, s, req)
}

// Turns are unique across a session's close and resume (re-review of
// b6b35f43): a steer held while turn A ends (cancelled, or finishing on its
// own) and the session is closed, resumed and runs turn B answers
// promptRequired, and B gets nothing from it, though the agent keys its
// inbox by Turn and ignores ctx.
func TestSteeringTurnUniqueAcrossResume(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cancel bool
	}{{"A cancelled", true}, {"A finished", false}} {
		t.Run(tc.name, func(t *testing.T) {
			r := &resumeSteer{
				barrierSteer: &barrierSteer{steerAgent: newSteerAgent(), entered: make(chan acp.Turn, 1), proceed: make(chan struct{})},
				turns:        make(chan acp.Turn, 2), finish: make(chan struct{}),
			}
			c, h, _, id := steerConn(t, r, acp.ServerOptions{})
			cx := ctx(t)
			promptA := "turn A (finishes)"
			if tc.cancel {
				promptA = "turn A"
			}
			first, err := c.Conn().Send(acp.MethodSessionPrompt, acp.PromptRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock(promptA)}})
			if err != nil {
				t.Fatal(err)
			}
			turnA := <-r.turns
			steer, err := c.Conn().Send(acp.MethodSessionSteering, acp.SteeringRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock("for A only")}})
			if err != nil {
				t.Fatal(err)
			}
			if got := <-r.entered; got != turnA {
				t.Fatalf("steer given turn %v, want A %v", got, turnA)
			}
			if tc.cancel {
				if err := c.Cancel(cx, id); err != nil {
					t.Fatal(err)
				}
			} else {
				close(r.finish)
			}
			var resp acp.PromptResponse
			if err := first.Wait(cx, &resp); err != nil {
				t.Fatal(err)
			}
			if err := c.CloseSession(cx, id); err != nil {
				t.Fatal(err)
			}
			if _, err := c.ResumeSession(cx, acp.ResumeSessionRequest{SessionID: id, Cwd: t.TempDir()}); err != nil {
				t.Fatal(err)
			}
			second, err := c.Conn().Send(acp.MethodSessionPrompt, acp.PromptRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock("turn B")}})
			if err != nil {
				t.Fatal(err)
			}
			turnB := <-r.turns
			if turnB == turnA {
				t.Fatalf("the resumed session's first turn equals A's: %v", turnB)
			}
			waitTurn(h)
			close(r.proceed)
			var out acp.SteeringResponse
			if err := steer.Wait(cx, &out); err != nil || out.Outcome != acp.SteeringPromptRequired {
				t.Fatalf("A's held steer = %+v, %v; want promptRequired", out, err)
			}
			if got, err := c.Steer(cx, id, []acp.ContentBlock{acp.TextBlock("for B")}); err != nil || got.Outcome != acp.SteeringInjected {
				t.Fatalf("steer for B = %+v, %v", got, err)
			}
			<-r.entered
			if err := second.Wait(cx, &resp); err != nil || resp.StopReason != acp.StopEndTurn {
				t.Fatalf("turn B = %+v, %v", resp, err)
			}
			for _, n := range h.take() {
				if strings.Contains(n.Update.Content.Text, "for A only") {
					t.Fatalf("A's steer reached the stream: %+v", n.Update)
				}
			}
		})
	}
}

// Turns are unique across connections too.
func TestTurnsUniqueAcrossConnections(t *testing.T) {
	seen := map[acp.Turn]bool{}
	for i := 0; i < 3; i++ {
		r := &resumeSteer{barrierSteer: &barrierSteer{steerAgent: newSteerAgent(), entered: make(chan acp.Turn, 1), proceed: make(chan struct{})},
			turns: make(chan acp.Turn, 1), finish: make(chan struct{})}
		close(r.finish)
		c, _, _, id := steerConn(t, r, acp.ServerOptions{})
		if _, err := c.Prompt(ctx(t), acp.PromptRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock("turn A (finishes)")}}); err != nil {
			t.Fatal(err)
		}
		turn := <-r.turns
		if seen[turn] {
			t.Fatalf("turn %v repeated on connection %d (session %s)", turn, i, id)
		}
		seen[turn] = true
	}
}
