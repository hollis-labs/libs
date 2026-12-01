package chat_test

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	chat "github.com/hollis-labs/libs/agent/chat"
	"github.com/hollis-labs/libs/agent/chat/chattest"
	chatstream "github.com/hollis-labs/libs/ui/ui-go/chatstream"
)

// steerRunner is the scripted runner whose runs take steered messages.
type steerRunner struct {
	*chattest.Scripted
	mu      sync.Mutex
	steered []string
	refuse  bool // Steer answers false: the runner's turn has just ended
	finish  bool // Steer lets the turn end before it returns: an agent that answers at once
}

type steerRun struct {
	chat.Run
	r *steerRunner
}

func (s *steerRunner) Start(ctx context.Context, turn chat.Turn) (chat.Run, error) {
	run, err := s.Scripted.Start(ctx, turn)
	if err != nil {
		return nil, err
	}
	return steerRun{Run: run, r: s}, nil
}

func (s *steerRunner) Info(ctx context.Context, conversationID string) (chat.Info, error) {
	info, err := s.Scripted.Info(ctx, conversationID)
	info.Steer = true
	return info, err
}

func (r steerRun) Steer(_ context.Context, text string) (bool, error) {
	r.r.mu.Lock()
	defer r.r.mu.Unlock()
	if r.r.refuse {
		return false, nil
	}
	r.r.steered = append(r.r.steered, text)
	if r.r.finish {
		r.r.Release("hold")
		time.Sleep(50 * time.Millisecond) // the run's end reaches the Service first
	}
	return true, nil
}

func (s *steerRunner) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.steered...)
}

func newSteerEnv(t *testing.T, opts ...envOption) (*env, *steerRunner) {
	t.Helper()
	sr := &steerRunner{Scripted: chattest.NewScripted()}
	opts = append([]envOption{withConfig(func(c *chat.Config) { c.Runner = sr })}, opts...)
	return newEnv(t, opts...), sr
}

func TestSteerCapability(t *testing.T) {
	e, _ := newSteerEnv(t)
	if caps := e.get(e.conversation())["capabilities"].(obj); caps["steer"] != true {
		t.Fatalf("capabilities = %v; a runner that steers sets steer", caps)
	}
	plain := newEnv(t)
	if caps := plain.get(plain.conversation())["capabilities"].(obj); caps["steer"] != false {
		t.Fatalf("capabilities = %v; the scripted runner does not steer", caps)
	}
	hooked, _ := newSteerEnv(t, withConfig(func(c *chat.Config) {
		c.Intercept = func(context.Context, *chat.Turn) chat.Outcome { return chat.Continue() }
	}))
	if caps := hooked.get(hooked.conversation())["capabilities"].(obj); caps["steer"] != false {
		t.Fatalf("capabilities = %v; a steered message would bypass the Intercept", caps)
	}
}

func TestSteerReachesTheRunningTurnWithoutStoppingIt(t *testing.T) {
	e, sr := newSteerEnv(t)
	conv := e.conversation()
	a := e.attach(conv, chat.RoleController, chat.StreamDeltas)
	s := e.stream(conv, a, "head")
	runID, _ := e.submit(conv, a, "hold")
	first := s.until(deltaText("Working"))

	out := e.must(http.StatusAccepted, "POST", "/conversations/"+conv+"/turns",
		obj{"attachment": a, "text": "also check the tests", "delivery": "now", "request_id": "r-1"})
	if out["run_id"] != runID {
		t.Fatalf("receipt %v; a steered message belongs to the active run %s", out, runID)
	}
	// A retry with the same request_id answers the same receipt and does not steer again.
	again := e.must(http.StatusAccepted, "POST", "/conversations/"+conv+"/turns",
		obj{"attachment": a, "text": "also check the tests", "delivery": "now", "request_id": "r-1"})
	if again["run_id"] != runID || again["cursor"] != out["cursor"] {
		t.Fatalf("retry receipt %v, first %v", again, out)
	}
	if got := sr.got(); len(got) != 1 || got[0] != "also check the tests" {
		t.Fatalf("steered %q", got)
	}
	steer := s.until(activityOf(chat.ActivitySteer))
	ev := steer[len(steer)-1]
	if ev.RunID != runID {
		t.Fatalf("chat.steer in run %q, want %q", ev.RunID, runID)
	}
	if v := value(t, ev); v["text"] != "also check the tests" || v["attachment"] != a || v["request_id"] != "r-1" {
		t.Fatalf("chat.steer value %v", v)
	}
	sr.Release("hold")
	rest := s.until(terminal)
	if last := rest[len(rest)-1]; last.Verb != chatstream.VerbRunFinish || last.RunID != runID {
		t.Fatalf("the run ended with %s; steering must not stop it", last.Verb)
	}
	wellFormed(t, ofRun(append(append(first, steer...), rest...), runID))
}

func TestSteerWithoutARunStartsOne(t *testing.T) {
	e, sr := newSteerEnv(t)
	conv := e.conversation()
	a := e.attach(conv, chat.RoleController, chat.StreamDeltas)
	s := e.stream(conv, a, "head")
	out := e.must(http.StatusAccepted, "POST", "/conversations/"+conv+"/turns",
		obj{"attachment": a, "text": "a fresh question", "delivery": "now"})
	evs := s.until(terminal)
	if run := ofRun(evs, out["run_id"].(string)); len(run) == 0 || run[0].Verb != chatstream.VerbRunStart || len(sr.got()) != 0 || len(sr.Turns()) != 1 {
		t.Fatalf("run %v, steered %q, turns %d", out["run_id"], sr.got(), len(sr.Turns()))
	}
	if msgs := committed(t, ofRun(evs, out["run_id"].(string))); msgs[0].Parts[0] != "text:a fresh question" {
		t.Fatalf("messages = %+v", msgs)
	}
}

func TestSteerFallsBackWhenTheRunnerTurnHasEnded(t *testing.T) {
	e, sr := newSteerEnv(t)
	sr.refuse = true
	conv := e.conversation()
	a := e.attach(conv, chat.RoleController, chat.StreamDeltas)
	s := e.stream(conv, a, "head")
	e.submit(conv, a, "hold")
	s.until(deltaText("Working"))
	// The runner says its turn has ended while the Service still has the run:
	// it is submitted as a new turn, which waits like any other.
	e.wantCode(http.StatusConflict, "run_active", "POST", "/conversations/"+conv+"/turns",
		obj{"attachment": a, "text": "too late", "delivery": "now"})
	sr.Release("hold")
	s.until(terminal)
}

func TestSteerRefusals(t *testing.T) {
	e := newEnv(t)
	conv := e.conversation()
	a := e.attach(conv, chat.RoleController, chat.StreamDeltas)
	s := e.stream(conv, a, "head")
	e.submit(conv, a, "hold")
	s.until(deltaText("Working"))
	e.wantCode(http.StatusConflict, "steer_unsupported", "POST", "/conversations/"+conv+"/turns",
		obj{"attachment": a, "text": "hi", "delivery": "now"})
	e.wantCode(http.StatusBadRequest, "invalid_request", "POST", "/conversations/"+conv+"/turns",
		obj{"attachment": a, "text": "hi", "delivery": "later"})
	viewer := e.attach(conv, chat.RoleViewer, chat.StreamDeltas)
	e.wantCode(http.StatusForbidden, "lease_required", "POST", "/conversations/"+conv+"/turns",
		obj{"attachment": viewer, "text": "hi", "delivery": "now"})
	e.runner.Release("hold")
	s.until(terminal)
}

func TestObservedRunStartCarriesTheMarker(t *testing.T) {
	e := newEnv(t)
	conv := e.conversation()
	viewer := e.attach(conv, chat.RoleViewer, chat.StreamDeltas)
	s := e.stream(conv, viewer, "head")
	turn := chat.Turn{Meta: []byte(`{"cause":"background_shell"}`)}
	if err := e.svc.Observe(bg(), conv, turn, e.runner.Play(chattest.Reply("the build ", "passed"))); err != nil {
		t.Fatal(err)
	}
	evs := s.until(terminal)
	start := evs[0]
	if start.Verb != chatstream.VerbRunStart || start.MetaString("origin") != chat.OriginRunner || start.MetaString("cause") != "background_shell" {
		t.Fatalf("run.start = %s", mustJSON(t, start))
	}
	for _, ev := range evs {
		if ev.Verb == chatstream.VerbMessageStart && ev.Role == "user" {
			t.Fatalf("a run with no text has no user message: %s", mustJSON(t, ev))
		}
	}
	wellFormed(t, evs)
}

func TestNotifyPublishesAConversationActivity(t *testing.T) {
	e := newEnv(t)
	conv := e.conversation()
	viewer := e.attach(conv, chat.RoleViewer, chat.StreamDeltas)
	s := e.stream(conv, viewer, "head")
	if err := e.svc.Notify(bg(), conv, "agent.background", map[string]any{"tasks": []any{}}); err != nil {
		t.Fatal(err)
	}
	evs := s.until(activityOf("agent.background"))
	if ev := evs[len(evs)-1]; ev.RunID != "" || value(t, ev)["tasks"] == nil {
		t.Fatalf("activity = %s", mustJSON(t, ev))
	}
	for _, kind := range []string{"", "chat.lease"} {
		if err := e.svc.Notify(bg(), conv, kind, nil); err == nil {
			t.Fatalf("Notify(%q) accepted a reserved kind", kind)
		}
	}
}

// A runner whose turn ends while it is taking the steered message: the message is still shown in
// the run, before its end.
func TestSteerIsShownWhenTheTurnEndsAtOnce(t *testing.T) {
	e, sr := newSteerEnv(t)
	sr.finish = true
	conv := e.conversation()
	a := e.attach(conv, chat.RoleController, chat.StreamDeltas)
	s := e.stream(conv, a, "head")
	runID, _ := e.submit(conv, a, "hold")
	first := s.until(deltaText("Working"))
	e.must(http.StatusAccepted, "POST", "/conversations/"+conv+"/turns",
		obj{"attachment": a, "text": "one more thing", "delivery": "now"})
	rest := s.until(terminal)
	run := ofRun(append(first, rest...), runID)
	steer, end := -1, -1
	for i, ev := range run {
		if ev.Verb == chatstream.VerbActivity && ev.Kind == chat.ActivitySteer {
			steer = i
		}
		if ev.IsTerminal() {
			end = i
		}
	}
	if steer < 0 || end < 0 || steer > end {
		t.Fatalf("chat.steer at %d, end at %d: the message must be in the run before its end", steer, end)
	}
	wellFormed(t, run)
}
