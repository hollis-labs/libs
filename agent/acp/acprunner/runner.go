package acprunner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"sync"

	acp "github.com/hollis-labs/libs/agent/acp"
	chat "github.com/hollis-labs/libs/agent/chat"
	chatstream "github.com/hollis-labs/libs/ui/ui-go/chatstream"
	acpdecoder "github.com/hollis-labs/libs/ui/ui-go/chatstream/adapter/acp"
)

// Config configures a Runner.
type Config struct {
	// Start connects to the agent: typically acp.StartProcess on its command.
	// It is called for the first turn and again after the connection ends.
	Start func(ctx context.Context) (acp.Transport, error)
	// Cwd is every session's working directory (absolute).
	Cwd string
	// MCPServers are handed to every session.
	MCPServers []acp.MCPServer
	// ClientInfo names the client in initialize.
	ClientInfo *acp.Implementation
	// Provider and Model go on run.start.
	Provider, Model string
}

// Runner is a chat.Runner over one ACP agent.
type Runner struct {
	cfg      Config
	replaced chan string

	mu       sync.Mutex
	client   *acp.ClientConn
	caps     acp.AgentCapabilities
	sessions map[string]string // conversation id -> ACP session id
	stale    map[string]bool   // sessions of a connection that has ended
	turns    map[string]*run   // ACP session id -> its turn in progress
}

var _ chat.Runner = (*Runner)(nil)

// New returns a Runner. Nothing starts until the first turn.
func New(cfg Config) *Runner {
	return &Runner{
		cfg: cfg, replaced: make(chan string, 16),
		sessions: map[string]string{}, stale: map[string]bool{}, turns: map[string]*run{},
	}
}

// Close ends the connection to the agent.
func (r *Runner) Close() error {
	r.mu.Lock()
	c := r.client
	r.client = nil
	r.mu.Unlock()
	if c == nil {
		return nil
	}
	return c.Close()
}

// Info implements chat.Runner. RunnerRef is the conversation's ACP session id,
// empty before its first turn.
func (r *Runner) Info(_ context.Context, conversationID string) (chat.Info, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return chat.Info{Deltas: true, Approvals: true, RunnerRef: r.sessions[conversationID]}, nil
}

// Record implements chat.Runner. ACP cannot add a turn to an agent's history,
// so a host's own answer is not recorded.
func (r *Runner) Record(context.Context, chat.Turn, string) error { return nil }

// Replaced implements chat.Runner.
func (r *Runner) Replaced() <-chan string { return r.replaced }

// connect returns the live connection, starting the agent if there is none.
func (r *Runner) connect(ctx context.Context) (*acp.ClientConn, error) {
	r.mu.Lock()
	c := r.client
	r.mu.Unlock()
	if c != nil {
		select {
		case <-c.Done():
		default:
			return c, nil
		}
	}
	t, err := r.cfg.Start(ctx)
	if err != nil {
		return nil, fmt.Errorf("acprunner: start agent: %w", err)
	}
	c = acp.NewClientConn(t, (*handler)(r), acp.ConnOptions{Observe: r.observe})
	resp, err := c.Initialize(ctx, acp.InitializeRequest{ClientInfo: r.cfg.ClientInfo})
	if err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("acprunner: initialize: %w", err)
	}
	if resp.ProtocolVersion != acp.ProtocolV1 {
		_ = c.Close()
		return nil, fmt.Errorf("acprunner: agent speaks ACP %d, want %d", resp.ProtocolVersion, acp.ProtocolV1)
	}
	r.mu.Lock()
	r.client, r.caps = c, resp.AgentCapabilities
	for _, id := range r.sessions {
		r.stale[id] = true
	}
	r.mu.Unlock()
	go r.watch(c)
	return c, nil
}

// watch ends the turns of a connection that has gone away.
func (r *Runner) watch(c *acp.ClientConn) {
	<-c.Done()
	err := c.Err()
	if err == nil {
		err = errors.New("acprunner: the agent's connection ended")
	}
	r.mu.Lock()
	var turns []*run
	for _, t := range r.turns {
		if t.client == c {
			turns = append(turns, t)
		}
	}
	r.mu.Unlock()
	for _, t := range turns {
		t.closeWith(err)
	}
}

// session returns the conversation's ACP session on c, creating or resuming
// it.
func (r *Runner) session(ctx context.Context, c *acp.ClientConn, conversationID string) (string, error) {
	r.mu.Lock()
	id, known := r.sessions[conversationID]
	stale := r.stale[id]
	caps := r.caps
	r.mu.Unlock()
	if known && !stale {
		return id, nil
	}
	if known {
		var err error
		switch {
		case caps.SessionCapabilities.Resume != nil:
			_, err = c.ResumeSession(ctx, acp.ResumeSessionRequest{SessionID: id, Cwd: r.cfg.Cwd, MCPServers: r.cfg.MCPServers})
		case caps.LoadSession:
			// The replayed history reaches no turn and is dropped.
			_, err = c.LoadSession(ctx, acp.LoadSessionRequest{SessionID: id, Cwd: r.cfg.Cwd, MCPServers: r.cfg.MCPServers})
		default:
			err = errors.New("the agent cannot resume sessions")
		}
		if err == nil {
			r.mu.Lock()
			delete(r.stale, id)
			r.mu.Unlock()
			return id, nil
		}
	}
	resp, err := c.NewSession(ctx, acp.NewSessionRequest{Cwd: r.cfg.Cwd, MCPServers: r.cfg.MCPServers})
	if err != nil {
		return "", fmt.Errorf("acprunner: session/new: %w", err)
	}
	r.mu.Lock()
	delete(r.stale, id)
	r.sessions[conversationID] = resp.SessionID
	r.mu.Unlock()
	if known {
		select {
		case r.replaced <- conversationID:
		default:
		}
	}
	return resp.SessionID, nil
}

// Start implements chat.Runner. A prompt that cannot be written (the agent
// has died and the runner has not noticed yet) is retried once on a new
// connection, after the session is resumed there.
func (r *Runner) Start(ctx context.Context, turn chat.Turn) (chat.Run, error) {
	t, err := r.start(ctx, turn)
	if errors.Is(err, errNotSent) {
		t, err = r.start(ctx, turn)
	}
	return t, err
}

var errNotSent = errors.New("acprunner: the prompt could not be sent")

func (r *Runner) start(ctx context.Context, turn chat.Turn) (*run, error) {
	c, err := r.connect(ctx)
	if err != nil {
		return nil, err
	}
	sessionID, err := r.session(ctx, c, turn.ConversationID)
	if err != nil {
		return nil, err
	}
	t := &run{
		r: r, client: c, sessionID: sessionID,
		dec:       acpdecoder.New().NewDecoder(chatstream.DecodeOptions{RunID: turn.RunID, Provider: r.cfg.Provider, Model: r.cfg.Model}),
		wake:      make(chan struct{}, 1),
		cancelled: make(chan struct{}),
		approvals: map[string]*approval{},
		results:   map[string]bool{},
	}
	r.mu.Lock()
	if _, busy := r.turns[sessionID]; busy {
		r.mu.Unlock()
		return nil, errors.New("acprunner: the conversation already has a turn in progress")
	}
	r.turns[sessionID] = t
	r.mu.Unlock()
	p, err := c.Conn().Send(acp.MethodSessionPrompt, acp.PromptRequest{SessionID: sessionID, Prompt: []acp.ContentBlock{acp.TextBlock(turn.Text)}})
	if err != nil {
		r.mu.Lock()
		delete(r.turns, sessionID)
		if r.client == c {
			r.client = nil
		}
		r.mu.Unlock()
		_ = c.Close()
		return nil, fmt.Errorf("%w: %w", errNotSent, err)
	}
	go func() {
		err := p.Wait(context.Background(), nil)
		// The response frame has already reached the decoder through the
		// observer; this only covers a turn that ended without one.
		if err == nil {
			err = errors.New("acprunner: the prompt ended without a decoded stop reason")
		}
		t.closeWith(err)
	}()
	return t, nil
}

// observe routes the agent's frames for a session to that session's turn.
// It runs on the connection's reading goroutine, before dispatch.
func (r *Runner) observe(dir acp.Direction, frame []byte) {
	f, err := acp.DecodeFrame(frame)
	if err != nil {
		return
	}
	if dir == acp.Outbound {
		// A prompt is seen here before it is written, so its id is known
		// before its response can arrive.
		if f.Kind == acp.FrameRequest && f.Method == acp.MethodSessionPrompt {
			var p acp.PromptRequest
			if json.Unmarshal(f.Params, &p) == nil {
				r.mu.Lock()
				if t := r.turns[p.SessionID]; t != nil {
					t.setPromptID(f.ID.String())
				}
				r.mu.Unlock()
			}
		}
		return
	}
	var t *run
	switch f.Kind {
	case acp.FrameResponse:
		t = r.turnByPrompt(f.ID)
	default:
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(f.Params, &p) != nil {
			return
		}
		r.mu.Lock()
		t = r.turns[p.SessionID]
		r.mu.Unlock()
	}
	if t != nil {
		t.feed(frame)
	}
}

// turnByPrompt finds the turn whose session/prompt has id.
func (r *Runner) turnByPrompt(id acp.ID) *run {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.turns {
		if t.getPromptID() == id.String() {
			return t
		}
	}
	return nil
}

type handler Runner

func (h *handler) SessionUpdate(context.Context, acp.SessionNotification) {}

// RequestPermission waits for the answer to the approval the decoder raised
// for this request.
func (h *handler) RequestPermission(ctx context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	r := (*Runner)(h)
	r.mu.Lock()
	t := r.turns[req.SessionID]
	r.mu.Unlock()
	if t == nil {
		return acp.Cancelled(), nil
	}
	a := t.approvalFor(req.ToolCall.ToolCallID)
	if a == nil {
		return acp.Cancelled(), nil
	}
	select {
	case d := <-a.answer:
		return acp.Selected(choose(req.Options, d)), nil
	case <-t.cancelled:
		return acp.Cancelled(), nil
	case <-ctx.Done():
		return acp.Cancelled(), nil
	}
}

// choose picks the offered option for a decision; with none of the right
// kind offered, an allow falls back to allow once and a deny to cancelled.
func choose(options []acp.PermissionOption, d chat.Decision) string {
	want := []acp.PermissionOptionKind{acp.PermissionRejectOnce, acp.PermissionRejectAlways}
	if d.Allow {
		want = []acp.PermissionOptionKind{acp.PermissionAllowOnce, acp.PermissionAllowAlways}
		if d.Scope == chat.ScopeConversation || d.Scope == chat.ScopeAlways {
			want = []acp.PermissionOptionKind{acp.PermissionAllowAlways, acp.PermissionAllowOnce}
		}
	}
	for _, k := range want {
		for _, o := range options {
			if o.Kind == k {
				return o.OptionID
			}
		}
	}
	return ""
}

type approval struct {
	callID string
	answer chan chat.Decision
	once   sync.Once
}

// run is one turn.
type run struct {
	r         *Runner
	client    *acp.ClientConn
	sessionID string

	mu        sync.Mutex
	promptID  string // guarded by idMu
	idMu      sync.Mutex
	dec       chatstream.Decoder
	queue     []chatstream.Event
	ended     bool
	wake      chan struct{}
	approvals map[string]*approval // approval id -> pending answer
	results   map[string]bool      // part ids of tool_result parts

	cancelOnce sync.Once
	cancelled  chan struct{}
}

func (t *run) setPromptID(id string) {
	t.idMu.Lock()
	defer t.idMu.Unlock()
	t.promptID = id
}

func (t *run) getPromptID() string {
	t.idMu.Lock()
	defer t.idMu.Unlock()
	return t.promptID
}

func (t *run) push(evs []chatstream.Event) {
	if len(evs) == 0 {
		return
	}
	for i, ev := range evs {
		switch {
		case ev.Verb == chatstream.VerbPartStart && ev.PartKind() == chatstream.PartToolResult:
			t.results[ev.PartID] = true
		case ev.Verb == chatstream.VerbPartEnd && t.results[ev.PartID]:
			evs[i].Final = resultFinal(ev.Final)
		}
	}
	t.queue = append(t.queue, evs...)
	for _, ev := range evs {
		if ev.Verb == chatstream.VerbApprovalRequest {
			t.approvals[ev.ApprovalID] = &approval{callID: ev.CallID, answer: make(chan chat.Decision, 1)}
		}
		if ev.Verb.Terminal() {
			t.ended = true
		}
	}
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// resultFinal gives a decoded tool_result final the "text" that chat requires
// of a whole tool_result part: the text of its content blocks, else its raw
// output, else its status. The ACP decoder's final carries status, content and
// raw_output but no text.
func resultFinal(final json.RawMessage) json.RawMessage {
	var f map[string]json.RawMessage
	if json.Unmarshal(final, &f) != nil {
		f = map[string]json.RawMessage{}
	}
	if _, ok := f["text"]; ok {
		return final
	}
	var text string
	var content []acp.ToolCallContent
	if json.Unmarshal(f["content"], &content) == nil {
		for _, c := range content {
			if c.Content != nil {
				text += c.Content.Text
			}
		}
	}
	if text == "" && len(f["raw_output"]) > 0 {
		if json.Unmarshal(f["raw_output"], &text) != nil {
			text = string(f["raw_output"])
		}
	}
	if text == "" {
		_ = json.Unmarshal(f["status"], &text)
	}
	f["text"], _ = json.Marshal(text)
	out, err := json.Marshal(f)
	if err != nil {
		return final
	}
	return out
}

func (t *run) feed(frame []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended {
		return
	}
	evs, err := t.dec.Decode(chatstream.Frame{Data: frame})
	if err != nil {
		return
	}
	t.push(evs)
	if t.ended {
		t.finish()
	}
}

// closeWith ends a turn that has not ended: the decoder closes what is open
// and reports the stream as truncated by cause.
func (t *run) closeWith(cause error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended {
		return
	}
	t.push(t.dec.Close(cause))
	t.ended = true
	t.finish()
}

// finish releases the session for the next turn. Called with t.mu held.
func (t *run) finish() {
	t.r.mu.Lock()
	if t.r.turns[t.sessionID] == t {
		delete(t.r.turns, t.sessionID)
	}
	t.r.mu.Unlock()
}

func (t *run) approvalFor(callID string) *approval {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, a := range t.approvals {
		if a.callID == callID {
			return a
		}
	}
	return nil
}

// Events implements chat.Run.
func (t *run) Events() iter.Seq2[chatstream.Event, error] {
	return func(yield func(chatstream.Event, error) bool) {
		for {
			t.mu.Lock()
			batch := t.queue
			t.queue = nil
			ended := t.ended
			t.mu.Unlock()
			for _, ev := range batch {
				if !yield(ev, nil) {
					return
				}
				if ev.Verb.Terminal() {
					return
				}
			}
			if ended && len(batch) == 0 {
				return
			}
			if len(batch) == 0 {
				<-t.wake
			}
		}
	}
}

// Cancel implements chat.Run.
func (t *run) Cancel() {
	t.cancelOnce.Do(func() {
		close(t.cancelled)
		go func() { _ = t.client.Cancel(context.Background(), t.sessionID) }()
	})
}

// Answer implements chat.Run.
func (t *run) Answer(_ context.Context, approvalID string, d chat.Decision) error {
	t.mu.Lock()
	a := t.approvals[approvalID]
	t.mu.Unlock()
	if a == nil {
		return fmt.Errorf("acprunner: no approval %q in this run", approvalID)
	}
	answered := false
	a.once.Do(func() {
		a.answer <- d
		answered = true
	})
	if !answered {
		return fmt.Errorf("acprunner: approval %q was already answered", approvalID)
	}
	return nil
}
