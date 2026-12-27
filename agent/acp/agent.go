package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
)

// Agent is what every ACP agent built on Server implements: create a session
// and run a turn. The optional interfaces below add the rest of the protocol,
// and Server advertises exactly the capabilities the value implements.
type Agent interface {
	// NewSession creates a session and returns its id. The agent owns the id
	// (for example a transcript id), so it can find the session again on
	// load or resume. req.Cwd is absolute and req.MCPServers are validated.
	NewSession(ctx context.Context, req NewSessionRequest) (NewSessionResponse, error)

	// Prompt runs one turn. It streams progress with s.Update, may ask for
	// permission with s.RequestPermission, and returns when the turn ends.
	// ctx is cancelled by session/cancel; Server then answers the prompt with
	// stopReason "cancelled" whatever Prompt returns, as the protocol requires.
	// Server runs one turn per session at a time: a prompt that arrives during
	// a turn is held and runs after it, in wire order (v2 forbids rejecting a
	// prompt for that; v1 does not say).
	Prompt(ctx context.Context, s *Session, req PromptRequest) (PromptResponse, error)
}

// SessionLoader serves v1 session/load (advertised as loadSession). It replays
// the session's history with s.Update before it returns.
type SessionLoader interface {
	LoadSession(ctx context.Context, s *Session, req LoadSessionRequest) (LoadSessionResponse, error)
}

// SessionResumer serves session/resume (sessionCapabilities.resume). When
// req.ReplayFrom is set it replays history from that cursor with s.Update;
// Server checks the cursor type first and sends replay_complete after
// ResumeSession returns, before the response. Server passes ReplayFrom on only
// when replay is in play (ServerOptions.ResumeReplay, or a v2 connection);
// otherwise it is nil and the agent must not replay, as v1 requires.
type SessionResumer interface {
	ResumeSession(ctx context.Context, s *Session, req ResumeSessionRequest) (ResumeSessionResponse, error)
}

// SessionLister serves session/list (sessionCapabilities.list).
type SessionLister interface {
	ListSessions(ctx context.Context, req ListSessionsRequest) (ListSessionsResponse, error)
}

// SessionCloser serves session/close (sessionCapabilities.close). Server has
// already cancelled the session's turn, if any.
type SessionCloser interface {
	CloseSession(ctx context.Context, s *Session) error
}

// ModeSetter serves session/set_mode.
type ModeSetter interface {
	SetMode(ctx context.Context, s *Session, modeID string) error
}

// ConfigOptionSetter serves session/set_config_option.
type ConfigOptionSetter interface {
	SetConfigOption(ctx context.Context, s *Session, req SetConfigOptionRequest) (SetConfigOptionResponse, error)
}

// Authenticator serves authenticate.
type Authenticator interface {
	Authenticate(ctx context.Context, req AuthenticateRequest) error
}

// ExtensionHandler serves extension methods: those whose name begins with "_".
// It is the hook for an agent's own protocol extensions; advertise them in
// ServerOptions.CapabilityMeta. Return ErrMethodNotFound for a method it does
// not know. Notifications run on the reading goroutine and must not block.
type ExtensionHandler interface {
	HandleExtension(ctx context.Context, method string, params json.RawMessage) (any, error)
	HandleExtensionNotification(ctx context.Context, method string, params json.RawMessage)
}

// ServerOptions configure a Server.
type ServerOptions struct {
	// Info names the agent in the initialize response.
	Info *Implementation
	// AuthMethods are advertised in the initialize response.
	AuthMethods []AuthMethod
	// PromptCapabilities and MCPCapabilities are advertised as given.
	PromptCapabilities PromptCapabilities
	MCPCapabilities    MCPCapabilities
	// CapabilityMeta is advertised as agentCapabilities._meta: where an agent
	// says which extensions it serves, under reverse-DNS keys.
	CapabilityMeta Meta
	// ResumeReplay has a SessionResumer serve replayFrom on v1 connections,
	// advertised as sessionCapabilities.resume._meta[MetaResumeReplay]. v1
	// says a resume MUST NOT replay, so without it replayFrom is ignored
	// (dropped before ResumeSession) on a v1 connection.
	ResumeReplay bool
	// InitializeMeta is advertised as the initialize result's top-level
	// _meta, for extensions clients look for there rather than under
	// agentCapabilities._meta. Server adds MetaSteering for a Steerer.
	InitializeMeta Meta
	// ReplayCursors are replayFrom types the agent serves besides "start".
	// A session/resume with any other type is refused with -32602.
	ReplayCursors []string
	// Conn configures each connection (frame observer, error sink).
	Conn ConnOptions
}

// Server is the agent side of ACP: it speaks the protocol, keeps the
// connection's sessions and turns, and calls the Agent for what only the agent
// knows. One Server may serve many connections, one Serve call each.
type Server struct {
	agent Agent
	opts  ServerOptions
}

// NewServer returns a Server for agent.
func NewServer(agent Agent, opts ServerOptions) *Server {
	return &Server{agent: agent, opts: opts}
}

// Capabilities are the agentCapabilities Server advertises for its Agent.
func (srv *Server) Capabilities() AgentCapabilities {
	caps := AgentCapabilities{
		PromptCapabilities: srv.opts.PromptCapabilities,
		MCPCapabilities:    srv.opts.MCPCapabilities,
		Meta:               srv.opts.CapabilityMeta,
	}
	_, caps.LoadSession = srv.agent.(SessionLoader)
	if _, ok := srv.agent.(SessionLister); ok {
		caps.SessionCapabilities.List = &Capability{}
	}
	if _, ok := srv.agent.(SessionCloser); ok {
		caps.SessionCapabilities.Close = &Capability{}
	}
	if _, ok := srv.agent.(SessionResumer); ok {
		caps.SessionCapabilities.Resume = &Capability{}
		if srv.opts.ResumeReplay {
			_ = caps.SessionCapabilities.Resume.Meta.Set(MetaResumeReplay, ResumeReplay{
				Cursors: append([]string{ReplayFromStart}, srv.opts.ReplayCursors...),
			})
		}
	}
	return caps
}

// InitializeMeta is the top-level _meta Server sends in the initialize
// result: ServerOptions.InitializeMeta, plus MetaSteering when the Agent is a
// Steerer.
func (srv *Server) InitializeMeta() Meta {
	var m Meta
	for k, v := range srv.opts.InitializeMeta {
		if m == nil {
			m = Meta{}
		}
		m[k] = v
	}
	if _, ok := srv.agent.(Steerer); ok {
		_ = m.Set(MetaSteering, SteeringSupport{Supported: true})
	}
	return m
}

// Serve runs one connection over t until it ends. Over stdio an agent's main
// is Serve(ctx, NewStdioTransport(os.Stdin, os.Stdout)).
func (srv *Server) Serve(ctx context.Context, t Transport) error {
	ac := &agentConn{srv: srv, sessions: map[string]*Session{}}
	ac.conn = NewConn(t, ac, srv.opts.Conn)
	return ac.conn.Serve(ctx)
}

type agentConn struct {
	srv  *Server
	conn *Conn

	mu          sync.Mutex
	initialized bool
	version     int // the negotiated protocol version
	client      ClientCapabilities
	sessions    map[string]*Session
}

func (ac *agentConn) session(id string) (*Session, error) {
	ac.mu.Lock()
	defer ac.mu.Unlock()
	s, ok := ac.sessions[id]
	if !ok {
		return nil, ErrUnknownSession(id)
	}
	return s, nil
}

// ErrUnknownSession is the error for a session that does not exist or is not
// active on the connection: -32002 with data.sessionId, as v1 says it SHOULD
// be.
func ErrUnknownSession(id string) *Error {
	data, _ := json.Marshal(struct {
		SessionID string `json:"sessionId"`
	}{id})
	return &Error{Code: CodeResourceNotFound, Message: "unknown session: " + id, Data: data}
}

// replayOnResume reports whether session/resume honours replayFrom here.
func (ac *agentConn) replayOnResume() bool {
	ac.mu.Lock()
	version := ac.version
	ac.mu.Unlock()
	return ac.srv.Capabilities().ReplayOnResume(version)
}

type ticketKey struct{}

// admit runs on the reading goroutine, in wire order, before a request gets
// its own goroutine. It queues a session/prompt on its session, so prompts
// held behind a turn run in the order they arrived.
func (ac *agentConn) admit(ctx context.Context, method string, params json.RawMessage) context.Context {
	if method != MethodSessionPrompt && method != MethodSessionSteering {
		return ctx
	}
	var p struct {
		SessionID string `json:"sessionId"`
	}
	if json.Unmarshal(params, &p) != nil {
		return ctx
	}
	ac.mu.Lock()
	s := ac.sessions[p.SessionID]
	ac.mu.Unlock()
	if s == nil {
		return ctx
	}
	if method == MethodSessionSteering {
		// A steer is for the turn running when it arrives, in wire order:
		// a session/cancel read before it covers that turn, so it finds
		// none.
		return context.WithValue(ctx, steerKey{}, s.admitSteer())
	}
	return context.WithValue(ctx, ticketKey{}, s.enqueue())
}

// attach registers a session for id, replacing an idle one of the same id.
func (ac *agentConn) attach(id, cwd string, servers []MCPServer) (*Session, error) {
	ac.mu.Lock()
	defer ac.mu.Unlock()
	if old, ok := ac.sessions[id]; ok && old.busy() {
		return nil, NewError(CodeInvalidRequest, "session "+id+" has a turn in progress")
	}
	s := &Session{id: id, cwd: cwd, mcp: servers, ac: ac}
	ac.sessions[id] = s
	return s, nil
}

func (ac *agentConn) detach(s *Session) {
	ac.mu.Lock()
	defer ac.mu.Unlock()
	if ac.sessions[s.id] == s {
		delete(ac.sessions, s.id)
	}
}

func decode[T any](params json.RawMessage) (T, error) {
	var v T
	if len(params) == 0 {
		return v, ErrInvalidParams("missing params")
	}
	if err := json.Unmarshal(params, &v); err != nil {
		return v, ErrInvalidParams(err.Error())
	}
	return v, nil
}

func checkSetup(cwd string, servers []MCPServer) error {
	if !filepath.IsAbs(cwd) {
		return ErrInvalidParams("cwd must be an absolute path")
	}
	for _, s := range servers {
		if err := s.Validate(); err != nil {
			return ErrInvalidParams(err.Error())
		}
	}
	return nil
}

func (ac *agentConn) HandleRequest(ctx context.Context, method string, params json.RawMessage) (any, error) {
	if method == MethodInitialize {
		return ac.initialize(params)
	}
	ac.mu.Lock()
	ready := ac.initialized
	ac.mu.Unlock()
	if !ready {
		return nil, NewError(CodeInvalidRequest, "initialize first")
	}
	a := ac.srv.agent
	switch method {
	case MethodAuthenticate:
		auth, ok := a.(Authenticator)
		if !ok {
			return nil, ErrMethodNotFound(method)
		}
		req, err := decode[AuthenticateRequest](params)
		if err != nil {
			return nil, err
		}
		return struct{}{}, auth.Authenticate(ctx, req)
	case MethodSessionNew:
		req, err := decode[NewSessionRequest](params)
		if err != nil {
			return nil, err
		}
		if err := checkSetup(req.Cwd, req.MCPServers); err != nil {
			return nil, err
		}
		resp, err := a.NewSession(ctx, req)
		if err != nil {
			return nil, err
		}
		if resp.SessionID == "" {
			return nil, NewError(CodeInternalError, "agent returned an empty session id")
		}
		if _, err := ac.attach(resp.SessionID, req.Cwd, req.MCPServers); err != nil {
			return nil, err
		}
		return resp, nil
	case MethodSessionLoad:
		loader, ok := a.(SessionLoader)
		if !ok {
			return nil, ErrMethodNotFound(method)
		}
		req, err := decode[LoadSessionRequest](params)
		if err != nil {
			return nil, err
		}
		return setup(ac, req.SessionID, req.Cwd, req.MCPServers, func(s *Session) (LoadSessionResponse, error) {
			return loader.LoadSession(ctx, s, req)
		})
	case MethodSessionResume:
		resumer, ok := a.(SessionResumer)
		if !ok {
			return nil, ErrMethodNotFound(method)
		}
		req, err := decode[ResumeSessionRequest](params)
		if err != nil {
			return nil, err
		}
		if !ac.replayOnResume() {
			// v1: replayFrom is not a v1 field, and a v1 resume MUST NOT
			// replay, so it is ignored like any unknown field.
			req.ReplayFrom = nil
		}
		if rf := req.ReplayFrom; rf != nil && rf.Type != ReplayFromStart && !slices.Contains(ac.srv.opts.ReplayCursors, rf.Type) {
			return nil, ErrInvalidParams("unsupported replayFrom type " + rf.Type)
		}
		return setup(ac, req.SessionID, req.Cwd, req.MCPServers, func(s *Session) (ResumeSessionResponse, error) {
			resp, err := resumer.ResumeSession(ctx, s, req)
			if err == nil && req.ReplayFrom != nil {
				err = s.Update(ctx, SessionUpdate{Kind: UpdateReplayComplete})
			}
			return resp, err
		})
	case MethodSessionList:
		lister, ok := a.(SessionLister)
		if !ok {
			return nil, ErrMethodNotFound(method)
		}
		req, err := decodeOptional[ListSessionsRequest](params)
		if err != nil {
			return nil, err
		}
		resp, err := lister.ListSessions(ctx, req)
		if err != nil {
			return nil, err
		}
		resp.Sessions = orEmpty(resp.Sessions)
		return resp, nil
	case MethodSessionClose:
		closer, ok := a.(SessionCloser)
		if !ok {
			return nil, ErrMethodNotFound(method)
		}
		req, err := decode[CloseSessionRequest](params)
		if err != nil {
			return nil, err
		}
		s, err := ac.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		s.close()
		ac.detach(s)
		return struct{}{}, closer.CloseSession(ctx, s)
	case MethodSessionPrompt:
		t, _ := ctx.Value(ticketKey{}).(*ticket)
		req, err := decode[PromptRequest](params)
		if err != nil {
			if t != nil {
				t.s.dequeue(t)
			}
			return nil, err
		}
		if t == nil {
			// The session was not there when the prompt arrived; it may have
			// been attached since (a load or resume answered meanwhile). Such
			// a prompt is queued now, not in wire order, so a session/cancel
			// read before this point does not cover it.
			s, err := ac.session(req.SessionID)
			if err != nil {
				return nil, err
			}
			t = s.enqueue()
		}
		return t.s.prompt(ctx, t, req)
	case MethodSessionSetMode:
		setter, ok := a.(ModeSetter)
		if !ok {
			return nil, ErrMethodNotFound(method)
		}
		req, err := decode[SetModeRequest](params)
		if err != nil {
			return nil, err
		}
		s, err := ac.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		return struct{}{}, setter.SetMode(ctx, s, req.ModeID)
	case MethodSessionSetConfig:
		setter, ok := a.(ConfigOptionSetter)
		if !ok {
			return nil, ErrMethodNotFound(method)
		}
		req, err := decode[SetConfigOptionRequest](params)
		if err != nil {
			return nil, err
		}
		s, err := ac.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		resp, err := setter.SetConfigOption(ctx, s, req)
		if err != nil {
			return nil, err
		}
		resp.ConfigOptions = orEmpty(resp.ConfigOptions)
		return resp, nil
	case MethodSessionSteering:
		if st, ok := a.(Steerer); ok {
			return ac.steer(ctx, st, params)
		}
	}
	if ext, ok := a.(ExtensionHandler); ok && IsExtensionMethod(method) {
		return ext.HandleExtension(ctx, method, params)
	}
	return nil, ErrMethodNotFound(method)
}

func decodeOptional[T any](params json.RawMessage) (T, error) {
	var v T
	if len(params) == 0 || string(params) == "null" {
		return v, nil
	}
	return decode[T](params)
}

// setup attaches a session for load or resume and runs the agent's handler
// with it; a failed handler leaves no session behind.
func setup[R any](ac *agentConn, id, cwd string, servers []MCPServer, run func(*Session) (R, error)) (R, error) {
	var zero R
	if id == "" {
		return zero, ErrInvalidParams("missing sessionId")
	}
	if err := checkSetup(cwd, servers); err != nil {
		return zero, err
	}
	s, err := ac.attach(id, cwd, servers)
	if err != nil {
		return zero, err
	}
	resp, err := run(s)
	if err != nil {
		ac.detach(s)
		return zero, err
	}
	return resp, nil
}

func (ac *agentConn) initialize(params json.RawMessage) (any, error) {
	req, err := decode[InitializeRequest](params)
	if err != nil {
		return nil, err
	}
	ac.mu.Lock()
	ac.initialized, ac.client = true, req.ClientCapabilities
	ac.version = ProtocolV1
	ac.mu.Unlock()
	return InitializeResponse{
		// v1 negotiation: the agent answers with the version it speaks, and a
		// client that cannot speak it disconnects.
		ProtocolVersion:   ProtocolV1,
		AgentCapabilities: ac.srv.Capabilities(),
		AuthMethods:       orEmpty(ac.srv.opts.AuthMethods),
		AgentInfo:         ac.srv.opts.Info,
		Meta:              ac.srv.InitializeMeta(),
	}, nil
}

func (ac *agentConn) HandleNotification(ctx context.Context, method string, params json.RawMessage) {
	switch method {
	case MethodSessionCancel:
		var n CancelNotification
		if json.Unmarshal(params, &n) != nil {
			return
		}
		if s, err := ac.session(n.SessionID); err == nil {
			s.cancelTurn()
		}
		return
	}
	if ext, ok := ac.srv.agent.(ExtensionHandler); ok && IsExtensionMethod(method) {
		ext.HandleExtensionNotification(ctx, method, params)
	}
}

// Session is one session on one connection, as the agent sees it: where it
// sends updates and asks for permission.
type Session struct {
	id  string
	cwd string
	mcp []MCPServer
	ac  *agentConn

	mu     sync.Mutex
	turn   context.CancelFunc
	cur    Turn            // the running turn, zero between turns
	curCtx context.Context // the running turn's context, nil between turns
	seq    uint64          // turns started
	cancel bool            // the current turn was cancelled by the client
	queue  []*ticket       // admitted prompts in wire order; queue[0] may run
	closed bool            // session/close: later prompts find the session gone
}

// ticket is one prompt's place in its session's queue.
type ticket struct {
	s     *Session
	ready chan struct{} // closed when the ticket reaches the head or is dropped
	woken bool
	// cancelled: a session/cancel or session/close came after the prompt, at
	// the head of the queue, before its turn began. It answers "cancelled"
	// without running.
	cancelled bool
	// dropped: a session/cancel or session/close came after the prompt while
	// it was held behind another. It answers -32800 without running.
	dropped bool
}

// ID is the session id.
func (s *Session) ID() string { return s.id }

// Cwd is the session's working directory, from session/new, load or resume.
func (s *Session) Cwd() string { return s.cwd }

// MCPServers are the MCP servers the client handed the session.
func (s *Session) MCPServers() []MCPServer { return slices.Clone(s.mcp) }

// ClientCapabilities are what the client advertised at initialize.
func (s *Session) ClientCapabilities() ClientCapabilities {
	s.ac.mu.Lock()
	defer s.ac.mu.Unlock()
	return s.ac.client
}

// Update sends one session/update. Updates go out in the order of the calls.
func (s *Session) Update(ctx context.Context, u SessionUpdate) error {
	return s.ac.conn.Notify(ctx, MethodSessionUpdate, SessionNotification{SessionID: s.id, Update: u})
}

// RequestPermission asks the client to approve call, offering options
// (DefaultPermissionOptions when nil), and waits for the answer. When ctx ends
// first (the turn was cancelled) it returns the cancelled outcome and ctx's
// error, as the client would answer a cancelled turn.
func (s *Session) RequestPermission(ctx context.Context, call ToolCallUpdate, options []PermissionOption) (PermissionOutcome, error) {
	if options == nil {
		options = DefaultPermissionOptions()
	}
	req := RequestPermissionRequest{SessionID: s.id, ToolCall: call, Options: options}
	var resp RequestPermissionResponse
	if err := s.ac.conn.Call(ctx, MethodRequestPermission, req, &resp); err != nil {
		if ctx.Err() != nil {
			return Cancelled().Outcome, err
		}
		return PermissionOutcome{}, err
	}
	switch resp.Outcome.Outcome {
	case OutcomeCancelled:
	case OutcomeSelected:
		if !slices.ContainsFunc(options, func(o PermissionOption) bool { return o.OptionID == resp.Outcome.OptionID }) {
			return PermissionOutcome{}, fmt.Errorf("acp: client selected an option that was not offered: %q", resp.Outcome.OptionID)
		}
	default:
		return PermissionOutcome{}, fmt.Errorf("acp: unknown permission outcome %q", resp.Outcome.Outcome)
	}
	return resp.Outcome, nil
}

// Allowed reports whether the outcome selected an allow option among options.
func (o PermissionOutcome) Allowed(options []PermissionOption) bool {
	if o.Outcome != OutcomeSelected {
		return false
	}
	if options == nil {
		options = DefaultPermissionOptions()
	}
	for _, opt := range options {
		if opt.OptionID == o.OptionID {
			return opt.Kind == PermissionAllowOnce || opt.Kind == PermissionAllowAlways
		}
	}
	return false
}

// Call sends an extension request to the client (method must begin with "_").
func (s *Session) Call(ctx context.Context, method string, params, result any) error {
	if !IsExtensionMethod(method) {
		return errors.New("acp: Session.Call is for extension methods; got " + method)
	}
	return s.ac.conn.Call(ctx, method, params, result)
}

// Notify sends an extension notification to the client.
func (s *Session) Notify(ctx context.Context, method string, params any) error {
	if !IsExtensionMethod(method) {
		return errors.New("acp: Session.Notify is for extension methods; got " + method)
	}
	return s.ac.conn.Notify(ctx, method, params)
}

func (s *Session) busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.turn != nil || len(s.queue) > 0
}

func (s *Session) enqueue() *ticket {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := &ticket{s: s, ready: make(chan struct{})}
	s.queue = append(s.queue, t)
	if len(s.queue) == 1 || s.closed {
		t.wake()
	}
	return t
}

// wake lets t run; s.mu is held.
func (t *ticket) wake() {
	if !t.woken {
		t.woken = true
		close(t.ready)
	}
}

func (s *Session) dequeue(t *ticket) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.Index(s.queue, t)
	if i < 0 {
		return
	}
	s.queue = slices.Delete(s.queue, i, i+1)
	if i == 0 && len(s.queue) > 0 {
		s.queue[0].wake()
	}
}

// close cancels as session/cancel does; prompts that arrive after it find the
// session gone.
func (s *Session) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.cancelLocked()
}

// cancelTurn handles session/cancel. It runs on the reading goroutine, as
// admit does, so the queue holds exactly the prompts that came before it.
func (s *Session) cancelTurn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelLocked()
}

// cancelLocked cancels the head prompt, running or not, and drops every held
// prompt; s.mu is held. Dropped prompts leave the queue now, so a prompt sent
// after the cancel waits only for the head.
func (s *Session) cancelLocked() {
	if s.turn != nil {
		s.cancel = true
		s.turn()
	}
	if len(s.queue) == 0 {
		return
	}
	if s.turn == nil {
		s.queue[0].cancelled = true
	}
	for _, t := range s.queue[1:] {
		t.dropped = true
		t.wake()
	}
	s.queue = s.queue[:1]
}

func (s *Session) prompt(ctx context.Context, t *ticket, req PromptRequest) (any, error) {
	defer s.dequeue(t)
	select {
	case <-t.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	turnCtx, stop := context.WithCancel(ctx)
	defer stop()
	s.mu.Lock()
	switch {
	case t.dropped:
		s.mu.Unlock()
		return nil, NewError(CodeRequestCancelled, "prompt dropped by session/cancel or session/close")
	case t.cancelled:
		s.mu.Unlock()
		return PromptResponse{StopReason: StopCancelled}, nil
	case s.closed:
		s.mu.Unlock()
		return nil, ErrUnknownSession(s.id)
	}
	s.seq++
	s.cur = Turn{session: s.id, seq: s.seq}
	turnCtx = context.WithValue(turnCtx, turnKey{}, s.cur)
	s.turn, s.curCtx, s.cancel = stop, turnCtx, false
	s.mu.Unlock()

	resp, err := s.ac.srv.agent.Prompt(turnCtx, s, req)

	s.mu.Lock()
	cancelled := s.cancel
	s.turn, s.cur, s.curCtx, s.cancel = nil, Turn{}, nil, false
	s.mu.Unlock()
	if cancelled {
		return PromptResponse{StopReason: StopCancelled, Meta: resp.Meta}, nil
	}
	if err != nil {
		return nil, err
	}
	if resp.StopReason == "" {
		resp.StopReason = StopEndTurn
	}
	return resp, nil
}
