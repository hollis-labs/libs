package acptest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	acp "github.com/hollis-labs/libs/agent/acp"
	hacp "github.com/hollis-labs/libs/harness/core/adapters/acp"
	runtimeevents "github.com/hollis-labs/libs/harness/core/adapters/runtimeevents"
	chatstream "github.com/hollis-labs/libs/ui/ui-go/chatstream"
	acpdecoder "github.com/hollis-labs/libs/ui/ui-go/chatstream/adapter/acp"
	"github.com/hollis-labs/libs/ui/ui-go/chatstream/conformance"
)

// stepTimeout bounds each wait. It is a failure deadline, never a way to
// order events.
const stepTimeout = 30 * time.Second

// Target is an ACP agent under test, run over stdio.
type Target struct {
	// Command is the agent's argv, for example {"nanite", "acp", "--dir", d}.
	Command []string
	// Env is added to the agent's environment.
	Env []string
	// Cwd is the session's working directory (absolute). Empty uses a
	// temporary directory.
	Cwd string
	// MCPServers are sent with session/new and on resume. Empty sends one
	// stdio server, "acptest-mcp", that the agent need not start.
	MCPServers []hacp.MCPServer
	// Prompt is a turn that ends on its own. Default "hello".
	Prompt string
	// PermissionPrompt is a turn that asks for permission exactly once and,
	// once allowed, ends on its own. Default PromptPermission.
	PermissionPrompt string
	// LongPrompt is a turn that sends at least one session/update and then
	// runs until it is cancelled. Default PromptLong.
	LongPrompt string
}

// EchoTarget is the echo agent, run from this test binary over store.
func EchoTarget(store string) Target {
	argv, env := EchoCommand(store)
	return Target{Command: argv, Env: env}
}

// EchoV1Target is the strict v1 echo agent (no replay on resume), run from
// this test binary over store.
func EchoV1Target(store string) Target {
	argv, env := EchoV1Command(store)
	return Target{Command: argv, Env: env}
}

// RunClientConformance drives target with the libs ACP client role
// (harness/core/adapters/acp's NDJSONBridgeClient) and decodes every turn
// with the chatstream ACP decoder, through:
//
//  1. a new session with cwd and mcpServers,
//  2. a turn with exactly one permission request, allowed,
//  3. a turn cancelled mid-way,
//  4. a process restart (the agent is killed, not closed),
//  5. a resume in a new process: session/load when the agent advertises
//     loadSession (v1), then a turn in the resumed session, and
//  6. session/resume through this module's own client role, when the agent
//     advertises resume. With replay in play (v2, or the agent advertises
//     acp.MetaResumeReplay) it resumes with replayFrom {"type":"start"} and
//     requires the history and then exactly one replay_complete before the
//     response. Otherwise (a v1 agent, which MUST NOT replay on resume) it
//     resumes without replayFrom and requires no replay. Either way a turn in
//     the resumed session must then end with end_turn. Both are checked on
//     the raw frames.
//
// The agent's stdio is recorded by a tap process, so the test binary must
// call Main from TestMain. Steps 5 and 6 together need at least one of
// loadSession and sessionCapabilities.resume.
func RunClientConformance(t *testing.T, target Target) {
	t.Helper()
	if !mainCalled.Load() {
		t.Fatal("acptest: call acptest.Main() first in TestMain")
	}
	if len(target.Command) == 0 {
		t.Fatal("acptest: Target.Command is empty")
	}
	if target.Cwd == "" {
		target.Cwd = t.TempDir()
	}
	if len(target.MCPServers) == 0 {
		target.MCPServers = []hacp.MCPServer{{Name: "acptest-mcp", Command: "acptest-mcp", Args: []string{"--stdio"}, Env: map[string]string{"ACPTEST_MCP": "1"}}}
	}
	if target.Prompt == "" {
		target.Prompt = "hello"
	}
	if target.PermissionPrompt == "" {
		target.PermissionPrompt = PromptPermission
	}
	if target.LongPrompt == "" {
		target.LongPrompt = PromptLong
	}
	r := &run{t: t, target: target}

	steps := []struct {
		name string
		fn   func(t *testing.T)
	}{
		{"NewSessionWithCwdAndMCPServers", r.newSession},
		{"TurnWithOnePermissionRequest", r.permissionTurn},
		{"Cancel", r.cancel},
		{"ProcessRestart", r.restart},
		{"ResumeWithSessionLoad", r.load},
		{"ResumeWithSessionResume", r.resume},
	}
	for _, s := range steps {
		if !t.Run(s.name, s.fn) {
			t.Fatalf("step %s failed; the steps after it depend on it", s.name)
		}
	}
}

type run struct {
	t      *testing.T
	target Target

	client    *launched
	sessionID string
	caps      initCaps
	firstText string // a user prompt the agent must replay
}

type initCaps struct {
	LoadSession         bool `json:"loadSession"`
	SessionCapabilities struct {
		Resume json.RawMessage `json:"resume"`
	} `json:"sessionCapabilities"`
}

// launched is one client process: the harness client, its tap and its events.
type launched struct {
	client *hacp.NDJSONBridgeClient
	tapDir string

	mu       sync.Mutex
	events   []runtimeevents.Event
	changed  chan struct{}
	closed   bool
	asked    []hacp.PermissionRequest
	pid      int
	offsetIn int
}

func (r *run) launch(t *testing.T, preset string) *launched {
	t.Helper()
	// The client outlives the step that launches it: its directory and
	// cleanup belong to the whole run.
	l := &launched{tapDir: r.t.TempDir(), changed: make(chan struct{})}
	bin, tapEnv, err := tapCommand(r.target.Command, r.target.Env, l.tapDir)
	if err != nil {
		t.Fatal(err)
	}
	l.client = hacp.NewNDJSONBridgeClient(hacp.NDJSONBridgeConfig{
		Component: "acptest",
		ResolveCommand: func(hacp.LaunchParams) (string, []string, error) {
			return bin, nil, nil
		},
		HandleNotification: func(c *hacp.NDJSONBridgeClient, method string, params json.RawMessage) {
			if method == acp.MethodSessionUpdate {
				c.Emit(runtimeevents.Event{Kind: runtimeevents.KindAgentDelta, TurnID: c.CurrentTurnID(), Payload: params})
			}
		},
	})
	go func() {
		for ev := range l.client.Events() {
			l.mu.Lock()
			l.events = append(l.events, ev)
			if ev.Kind == runtimeevents.KindProcessStarted {
				var p struct {
					PID int `json:"pid"`
				}
				_ = json.Unmarshal(ev.Payload, &p)
				l.pid = p.PID
			}
			close(l.changed)
			l.changed = make(chan struct{})
			l.mu.Unlock()
		}
		l.mu.Lock()
		l.closed = true
		close(l.changed)
		l.changed = make(chan struct{})
		l.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	err = l.client.Launch(ctx, hacp.LaunchParams{
		Cwd:             r.target.Cwd,
		Env:             append(os.Environ(), tapEnv...),
		MCPServers:      r.target.MCPServers,
		SessionIDPreset: preset,
		BestEffortPermissionRequestResponder: func(_ context.Context, req hacp.PermissionRequest) (hacp.PermissionSelection, error) {
			l.mu.Lock()
			l.asked = append(l.asked, req)
			l.mu.Unlock()
			for _, o := range req.Options {
				if o.Kind == hacp.PermissionAllowOnce {
					return hacp.SelectPermissionOption(o.OptionID), nil
				}
			}
			return hacp.PermissionSelection{}, errors.New("acptest: no allow_once option offered")
		},
	})
	if err != nil {
		t.Fatalf("Launch: %v\nagent wrote:\n%s", err, readTap(l.tapDir, TapOut))
	}
	r.t.Cleanup(func() { _ = l.client.Close(context.Background()) })
	return l
}

// waitEvent waits for the first event at or after index from that matches.
func (l *launched) waitEvent(t *testing.T, from int, what string, match func(runtimeevents.Event) bool) (runtimeevents.Event, int) {
	t.Helper()
	deadline := time.After(stepTimeout)
	for {
		l.mu.Lock()
		for i := from; i < len(l.events); i++ {
			if match(l.events[i]) {
				ev := l.events[i]
				l.mu.Unlock()
				return ev, i
			}
		}
		closed, changed := l.closed, l.changed
		l.mu.Unlock()
		if closed {
			t.Fatalf("the client's events ended before %s", what)
		}
		select {
		case <-changed:
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func (l *launched) eventCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.events)
}

func kind(k runtimeevents.EventKind) func(runtimeevents.Event) bool {
	return func(ev runtimeevents.Event) bool { return ev.Kind == k }
}

func readTap(dir, name string) []byte {
	b, _ := os.ReadFile(dir + string(os.PathSeparator) + name)
	return b
}

// tapFrames returns the complete lines of one tap file.
func tapFrames(dir, name string) [][]byte {
	var out [][]byte
	sc := bufio.NewScanner(bytes.NewReader(readTap(dir, name)))
	sc.Buffer(make([]byte, 64<<10), acp.MaxFrameBytes+1)
	for sc.Scan() {
		if line := bytes.TrimSpace(sc.Bytes()); len(line) > 0 {
			out = append(out, slices.Clone(line))
		}
	}
	return out
}

// findRequest returns the first frame in frames that is a request for method.
func findRequest(frames [][]byte, method string) (acp.Frame, bool) {
	for _, data := range frames {
		f, err := acp.DecodeFrame(data)
		if err == nil && f.Kind == acp.FrameRequest && f.Method == method {
			return f, true
		}
	}
	return acp.Frame{}, false
}

// response returns the response to id in frames.
func response(frames [][]byte, id acp.ID) (acp.Frame, bool) {
	for _, data := range frames {
		f, err := acp.DecodeFrame(data)
		if err == nil && f.Kind == acp.FrameResponse && f.ID.String() == id.String() {
			return f, true
		}
	}
	return acp.Frame{}, false
}

// turn runs one prompt to its end and decodes the agent's frames for it.
func (r *run) turn(t *testing.T, l *launched, text string, during func(turnID string)) (runtimeevents.Event, []chatstream.Event) {
	t.Helper()
	outBefore := len(tapFrames(l.tapDir, TapOut))
	from := l.eventCount()
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	if err := l.client.Prompt(ctx, text); err != nil {
		t.Fatalf("Prompt(%q): %v", text, err)
	}
	started, _ := l.waitEvent(t, from, "turn.started", kind(runtimeevents.KindTurnStarted))
	if during != nil {
		during(started.TurnID)
	}
	end, _ := l.waitEvent(t, from, "the turn's end", func(ev runtimeevents.Event) bool {
		return ev.TurnID == started.TurnID && (ev.Kind == runtimeevents.KindTurnCompleted || ev.Kind == runtimeevents.KindTurnFailed)
	})
	frames := tapFrames(l.tapDir, TapOut)[outBefore:]
	return end, decodeTurn(t, frames)
}

// decodeTurn feeds one turn's agent frames to the chatstream ACP decoder and
// checks the result is a well-formed stream.
func decodeTurn(t *testing.T, frames [][]byte) []chatstream.Event {
	t.Helper()
	dec := acpdecoder.New().NewDecoder(conformance.DecodeOptions())
	var evs []chatstream.Event
	for _, data := range frames {
		out, err := dec.Decode(chatstream.Frame{Data: data})
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		evs = append(evs, out...)
	}
	evs = append(evs, dec.Close(nil)...)
	conformance.Check(t, evs)
	return evs
}

func stopReason(ev runtimeevents.Event) string {
	var p struct {
		StopReason string `json:"stop_reason"`
		Error      string `json:"error"`
	}
	_ = json.Unmarshal(ev.Payload, &p)
	if ev.Kind == runtimeevents.KindTurnFailed {
		return "failed: " + p.Error
	}
	return p.StopReason
}

func verbs(evs []chatstream.Event, v chatstream.Verb) []chatstream.Event {
	var out []chatstream.Event
	for _, ev := range evs {
		if ev.Verb == v {
			out = append(out, ev)
		}
	}
	return out
}

func (r *run) newSession(t *testing.T) {
	r.client = r.launch(t, "")
	r.sessionID = hacp.ProviderSessionID(r.client.client)
	if r.sessionID == "" {
		t.Fatal("no session id after Launch")
	}
	r.client.waitEvent(t, 0, "session.ready", kind(runtimeevents.KindSessionReady))

	in := tapFrames(r.client.tapDir, TapIn)
	out := tapFrames(r.client.tapDir, TapOut)
	initReq, ok := findRequest(in, acp.MethodInitialize)
	if !ok {
		t.Fatal("no initialize on the wire")
	}
	initResp, ok := response(out, initReq.ID)
	if !ok || initResp.Error != nil {
		t.Fatalf("initialize response = %+v", initResp)
	}
	var init struct {
		AgentCapabilities initCaps `json:"agentCapabilities"`
	}
	if err := json.Unmarshal(initResp.Result, &init); err != nil {
		t.Fatalf("initialize result: %v", err)
	}
	r.caps = init.AgentCapabilities

	req, ok := findRequest(in, acp.MethodSessionNew)
	if !ok {
		t.Fatal("no session/new on the wire")
	}
	var p acp.NewSessionRequest
	if err := json.Unmarshal(req.Params, &p); err != nil {
		t.Fatalf("session/new params: %v", err)
	}
	if p.Cwd != r.target.Cwd {
		t.Errorf("session/new cwd = %q, want %q", p.Cwd, r.target.Cwd)
	}
	for _, want := range r.target.MCPServers {
		if !slices.ContainsFunc(p.MCPServers, func(s acp.MCPServer) bool { return s.Name == want.Name }) {
			t.Errorf("session/new mcpServers %+v lacks %q", p.MCPServers, want.Name)
		}
	}
	resp, ok := response(out, req.ID)
	if !ok || resp.Error != nil {
		t.Fatalf("session/new response = %+v", resp)
	}
	var created acp.NewSessionResponse
	if err := json.Unmarshal(resp.Result, &created); err != nil || created.SessionID != r.sessionID {
		t.Fatalf("session/new result %s, client has session %q", resp.Result, r.sessionID)
	}
}

func (r *run) permissionTurn(t *testing.T) {
	end, evs := r.turn(t, r.client, r.target.PermissionPrompt, nil)
	if got := stopReason(end); got != string(acp.StopEndTurn) {
		t.Errorf("permission turn ended %q, want end_turn", got)
	}
	r.client.mu.Lock()
	asked := slices.Clone(r.client.asked)
	r.client.mu.Unlock()
	if len(asked) != 1 {
		t.Fatalf("the agent asked for permission %d times, want 1", len(asked))
	}
	if asked[0].SessionID != r.sessionID || asked[0].ToolCall.ToolCallID == "" {
		t.Errorf("permission request = %+v", asked[0])
	}
	approvals := verbs(evs, chatstream.VerbApprovalRequest)
	if len(approvals) != 1 {
		t.Fatalf("decoded %d approval.request events, want 1", len(approvals))
	}
	if approvals[0].CallID != asked[0].ToolCall.ToolCallID {
		t.Errorf("approval call id %q, want the tool call %q", approvals[0].CallID, asked[0].ToolCall.ToolCallID)
	}
	if last := evs[len(evs)-1]; last.Verb != chatstream.VerbRunFinish {
		t.Errorf("decoded turn ended with %s, want run.finish", last.Verb)
	}
	// The answer went back on the wire as the selected allow option.
	for _, data := range tapFrames(r.client.tapDir, TapIn) {
		f, err := acp.DecodeFrame(data)
		if err != nil || f.Kind != acp.FrameResponse || f.ID.String() != approvals[0].ApprovalID {
			continue
		}
		var resp acp.RequestPermissionResponse
		if json.Unmarshal(f.Result, &resp) != nil || resp.Outcome.Outcome != acp.OutcomeSelected {
			t.Errorf("permission answer on the wire = %s", data)
		}
		r.firstText = r.target.PermissionPrompt
		return
	}
	t.Errorf("no answer to permission request %s on the wire", approvals[0].ApprovalID)
}

func (r *run) cancel(t *testing.T) {
	l := r.client
	end, evs := r.turn(t, l, r.target.LongPrompt, func(turnID string) {
		l.waitEvent(t, 0, "the long turn's first session/update", func(ev runtimeevents.Event) bool {
			return ev.Kind == runtimeevents.KindAgentDelta && ev.TurnID == turnID
		})
		ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
		defer cancel()
		if err := l.client.Cancel(ctx); err != nil {
			t.Fatalf("Cancel: %v", err)
		}
	})
	if got := stopReason(end); got != string(acp.StopCancelled) {
		t.Errorf("cancelled turn ended %q, want %q", got, acp.StopCancelled)
	}
	if last := evs[len(evs)-1]; last.Verb != chatstream.VerbRunAbort {
		t.Errorf("decoded cancelled turn ended with %s, want run.abort", last.Verb)
	}
	if _, ok := findRequest(tapFrames(l.tapDir, TapIn), acp.MethodSessionCancel); ok {
		t.Error("session/cancel was sent as a request; it is a notification")
	}
	if !slices.ContainsFunc(tapFrames(l.tapDir, TapIn), func(data []byte) bool {
		f, err := acp.DecodeFrame(data)
		return err == nil && f.Kind == acp.FrameNotification && f.Method == acp.MethodSessionCancel
	}) {
		t.Error("no session/cancel notification on the wire")
	}
}

func (r *run) restart(t *testing.T) {
	l := r.client
	l.mu.Lock()
	pid := l.pid
	l.mu.Unlock()
	if pid == 0 {
		t.Fatal("no process.started pid")
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Kill(); err != nil {
		t.Fatalf("kill agent process: %v", err)
	}
	deadline := time.After(stepTimeout)
	for {
		l.mu.Lock()
		closed, changed := l.closed, l.changed
		l.mu.Unlock()
		if closed {
			break
		}
		select {
		case <-changed:
		case <-deadline:
			t.Fatal("the client did not notice the agent process ending")
		}
	}
	_ = l.client.Close(context.Background())
}

func (r *run) load(t *testing.T) {
	if !r.caps.LoadSession {
		t.Skip("the agent does not advertise loadSession; resume is checked with session/resume")
	}
	l := r.launch(t, r.sessionID)
	r.client = l
	if got := hacp.ProviderSessionID(l.client); got != r.sessionID {
		t.Fatalf("resumed session id %q, want %q", got, r.sessionID)
	}
	l.waitEvent(t, 0, "session.ready", kind(runtimeevents.KindSessionReady))
	l.mu.Lock()
	for _, ev := range l.events {
		if ev.Kind == runtimeevents.KindSessionLost {
			t.Errorf("session.lost on resume: %s", ev.Payload)
		}
	}
	l.mu.Unlock()
	in, out := tapFrames(l.tapDir, TapIn), tapFrames(l.tapDir, TapOut)
	req, ok := findRequest(in, acp.MethodSessionLoad)
	if !ok {
		t.Fatal("no session/load on the wire")
	}
	var p acp.LoadSessionRequest
	if err := json.Unmarshal(req.Params, &p); err != nil || p.SessionID != r.sessionID || p.Cwd != r.target.Cwd || len(p.MCPServers) != len(r.target.MCPServers) {
		t.Errorf("session/load params = %s", req.Params)
	}
	if !replayed(out, r.sessionID, r.firstText) {
		t.Errorf("session/load did not replay the user prompt %q", r.firstText)
	}
	end, evs := r.turn(t, l, r.target.Prompt, nil)
	if got := stopReason(end); got != string(acp.StopEndTurn) {
		t.Errorf("turn after resume ended %q, want end_turn", got)
	}
	if last := evs[len(evs)-1]; last.Verb != chatstream.VerbRunFinish {
		t.Errorf("decoded turn after resume ended with %s, want run.finish", last.Verb)
	}
	_ = l.client.Close(context.Background())
}

// replayed reports whether frames hold a user_message_chunk of text for the
// session.
func replayed(frames [][]byte, sessionID, text string) bool {
	for _, data := range frames {
		f, err := acp.DecodeFrame(data)
		if err != nil || f.Method != acp.MethodSessionUpdate {
			continue
		}
		var n acp.SessionNotification
		if json.Unmarshal(f.Params, &n) == nil && n.SessionID == sessionID &&
			n.Update.Kind == acp.UpdateUserMessageChunk && n.Update.Content != nil && n.Update.Content.Text == text {
			return true
		}
	}
	return false
}

// allowAll is a ClientHandler that allows every permission request. Step 6
// asserts on the wire frames, not on what the handler sees.
type allowAll struct{}

func (allowAll) SessionUpdate(context.Context, acp.SessionNotification) {}

func (allowAll) RequestPermission(_ context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	for _, o := range req.Options {
		if o.Kind == acp.PermissionAllowOnce {
			return acp.Selected(o.OptionID), nil
		}
	}
	return acp.Cancelled(), nil
}

// wireTap records a connection's frames in wire order.
type wireTap struct {
	mu     sync.Mutex
	frames []tapped
}

type tapped struct {
	dir  acp.Direction
	data []byte
}

func (w *wireTap) observe(dir acp.Direction, frame []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.frames = append(w.frames, tapped{dir, slices.Clone(frame)})
}

// between returns the inbound session/update notifications that arrived after
// the outbound request for method and before its response, and whether the
// response arrived.
func (w *wireTap) between(method string) ([]acp.SessionNotification, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var id *acp.ID
	var updates []acp.SessionNotification
	for _, fr := range w.frames {
		f, err := acp.DecodeFrame(fr.data)
		if err != nil {
			continue
		}
		switch {
		case id == nil:
			if fr.dir == acp.Outbound && f.Kind == acp.FrameRequest && f.Method == method {
				id = &f.ID
			}
		case fr.dir == acp.Inbound && f.Kind == acp.FrameResponse && f.ID.String() == id.String():
			return updates, true
		case fr.dir == acp.Inbound && f.Kind == acp.FrameNotification && f.Method == acp.MethodSessionUpdate:
			var n acp.SessionNotification
			if json.Unmarshal(f.Params, &n) == nil {
				updates = append(updates, n)
			}
		}
	}
	return updates, false
}

// count returns how many inbound session/update frames are of kind.
func (w *wireTap) count(kind string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, fr := range w.frames {
		f, err := acp.DecodeFrame(fr.data)
		if err != nil || fr.dir != acp.Inbound || f.Method != acp.MethodSessionUpdate {
			continue
		}
		var sn acp.SessionNotification
		if json.Unmarshal(f.Params, &sn) == nil && sn.Update.Kind == kind {
			n++
		}
	}
	return n
}

func (r *run) resume(t *testing.T) {
	if len(r.caps.SessionCapabilities.Resume) == 0 || string(r.caps.SessionCapabilities.Resume) == "null" {
		if !r.caps.LoadSession {
			t.Fatal("the agent advertises neither loadSession nor sessionCapabilities.resume: a session cannot survive a restart")
		}
		t.Skip("the agent does not advertise sessionCapabilities.resume")
	}
	cmd := exec.Command(r.target.Command[0], r.target.Command[1:]...) //nolint:gosec // the test's agent
	cmd.Env = append(os.Environ(), r.target.Env...)
	cmd.Stderr = os.Stderr
	proc, err := acp.StartProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	tap := &wireTap{}
	c := acp.NewClientConn(proc, allowAll{}, acp.ConnOptions{Observe: tap.observe})
	defer func() {
		_ = c.Close()
		_ = proc.Wait()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	init, err := c.Initialize(ctx, acp.InitializeRequest{ClientInfo: &acp.Implementation{Name: "acptest", Version: "0"}})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	var servers []acp.MCPServer
	for _, s := range r.target.MCPServers {
		servers = append(servers, FromHarnessMCPServer(s))
	}
	req := acp.ResumeSessionRequest{SessionID: r.sessionID, Cwd: r.target.Cwd, MCPServers: servers}
	replay := init.AgentCapabilities.ReplayOnResume(init.ProtocolVersion)
	if replay {
		req.ReplayFrom = &acp.ReplayFrom{Type: acp.ReplayFromStart}
	}
	t.Logf("protocol %d, replay on resume: %v", init.ProtocolVersion, replay)
	if _, err := c.ResumeSession(ctx, req); err != nil {
		t.Fatalf("session/resume (replay %v): %v", replay, err)
	}
	updates, answered := tap.between(acp.MethodSessionResume)
	if !answered {
		t.Fatal("no session/resume request and response on the wire")
	}
	completes := tap.count(acp.UpdateReplayComplete)
	if replay {
		if completes != 1 {
			t.Errorf("session/resume with replayFrom sent %d replay_complete updates, want exactly 1", completes)
		}
		if len(updates) == 0 || updates[len(updates)-1].Update.Kind != acp.UpdateReplayComplete {
			t.Errorf("session/resume with replayFrom: the last session/update before the response is not replay_complete (%d updates)", len(updates))
		}
		if !slices.ContainsFunc(updates, func(n acp.SessionNotification) bool {
			return n.SessionID == r.sessionID && n.Update.Kind == acp.UpdateUserMessageChunk && n.Update.Content != nil && n.Update.Content.Text == r.firstText
		}) {
			t.Errorf("session/resume did not replay the user prompt %q", r.firstText)
		}
	} else {
		// v1: a resume MUST NOT replay the conversation.
		if completes != 0 {
			t.Errorf("v1 session/resume sent %d replay_complete updates, want none", completes)
		}
		for _, n := range updates {
			switch n.Update.Kind {
			case acp.UpdateUserMessageChunk, acp.UpdateAgentMessageChunk, acp.UpdateAgentThoughtChunk, acp.UpdateToolCall, acp.UpdateToolCallUpdate:
				t.Errorf("v1 session/resume replayed a %s update before its response", n.Update.Kind)
			}
		}
	}
	resp, err := c.Prompt(ctx, acp.PromptRequest{SessionID: r.sessionID, Prompt: []acp.ContentBlock{acp.TextBlock(r.target.Prompt)}})
	if err != nil || resp.StopReason != acp.StopEndTurn {
		t.Fatalf("prompt after session/resume = %+v, %v", resp, err)
	}
}

// FromHarnessMCPServer converts the harness client's MCPServer to the wire
// type, in the same shape the harness client sends (entries sorted by name).
func FromHarnessMCPServer(s hacp.MCPServer) acp.MCPServer {
	nv := func(m map[string]string) []acp.NameValue {
		out := make([]acp.NameValue, 0, len(m))
		for k, v := range m {
			out = append(out, acp.NameValue{Name: k, Value: v})
		}
		slices.SortFunc(out, func(a, b acp.NameValue) int { return strings.Compare(a.Name, b.Name) })
		return out
	}
	if s.URL != "" {
		return acp.MCPServer{Type: "http", Name: s.Name, URL: s.URL, Headers: nv(s.Headers)}
	}
	return acp.MCPServer{Name: s.Name, Command: s.Command, Args: slices.Clone(s.Args), Env: nv(s.Env)}
}
