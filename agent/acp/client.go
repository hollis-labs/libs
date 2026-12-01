package acp

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
)

// ClientHandler is what a client serves for its agent.
type ClientHandler interface {
	// SessionUpdate receives each session/update in wire order, on the
	// reading goroutine: it must not block.
	SessionUpdate(ctx context.Context, n SessionNotification)
	// RequestPermission answers a permission request. It runs on its own
	// goroutine and may wait for a person; ctx ends with the connection.
	RequestPermission(ctx context.Context, req RequestPermissionRequest) (RequestPermissionResponse, error)
}

// ClientConn is the client side of ACP over one connection: typed calls for
// every agent method, and dispatch of what the agent sends to a ClientHandler.
// It advertises no fs or terminal capability (v2 removes both), so the agent
// methods fs/* and terminal/* are refused. A ClientHandler that also implements
// ExtensionHandler serves the agent's extension methods.
type ClientConn struct {
	conn *Conn
	h    ClientHandler
	done chan struct{}
	err  error

	mu   sync.Mutex
	init *InitializeResponse // the agent's answer to Initialize
}

// ErrReplayUnsupported is returned by ResumeSession for a ReplayFrom the agent
// would ignore: on v1 an agent replays on resume only when it advertises
// MetaResumeReplay (see AgentCapabilities.ReplayOnResume).
var ErrReplayUnsupported = errors.New("acp: the agent does not replay on session/resume")

// NewClientConn starts a client connection over t. It serves the connection
// in the background until the transport ends or Close is called.
func NewClientConn(t Transport, h ClientHandler, opts ConnOptions) *ClientConn {
	c := &ClientConn{h: h, done: make(chan struct{})}
	c.conn = NewConn(t, clientDispatch{c}, opts)
	go func() {
		c.err = c.conn.Serve(context.Background())
		close(c.done)
	}()
	return c
}

// Done is closed when the connection has ended.
func (c *ClientConn) Done() <-chan struct{} { return c.done }

// Err is why the connection ended, once Done is closed: nil for a clean EOF.
func (c *ClientConn) Err() error {
	<-c.done
	return c.err
}

// Close ends the connection and waits for it.
func (c *ClientConn) Close() error {
	err := c.conn.Close()
	<-c.done
	return err
}

// Conn is the underlying connection, for extension calls.
func (c *ClientConn) Conn() *Conn { return c.conn }

type clientDispatch struct{ c *ClientConn }

func (d clientDispatch) HandleRequest(ctx context.Context, method string, params json.RawMessage) (any, error) {
	if method == MethodRequestPermission {
		req, err := decode[RequestPermissionRequest](params)
		if err != nil {
			return nil, err
		}
		return d.c.h.RequestPermission(ctx, req)
	}
	if ext, ok := d.c.h.(ExtensionHandler); ok && IsExtensionMethod(method) {
		return ext.HandleExtension(ctx, method, params)
	}
	return nil, ErrMethodNotFound(method)
}

func (d clientDispatch) HandleNotification(ctx context.Context, method string, params json.RawMessage) {
	if method == MethodSessionUpdate {
		var n SessionNotification
		if err := json.Unmarshal(params, &n); err != nil {
			d.c.conn.report(err)
			return
		}
		d.c.h.SessionUpdate(ctx, n)
		return
	}
	if ext, ok := d.c.h.(ExtensionHandler); ok && IsExtensionMethod(method) {
		ext.HandleExtensionNotification(ctx, method, params)
	}
}

// Initialize sends initialize. A zero ProtocolVersion asks for ProtocolV1.
func (c *ClientConn) Initialize(ctx context.Context, req InitializeRequest) (InitializeResponse, error) {
	if req.ProtocolVersion == 0 {
		req.ProtocolVersion = ProtocolV1
	}
	var resp InitializeResponse
	if err := c.conn.Call(ctx, MethodInitialize, req, &resp); err != nil {
		return resp, err
	}
	c.mu.Lock()
	c.init = &resp
	c.mu.Unlock()
	return resp, nil
}

// ReplayOnResume reports whether the agent, as initialized, honours
// ReplayFrom on session/resume. It is false before Initialize.
func (c *ClientConn) ReplayOnResume() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.init != nil && c.init.AgentCapabilities.ReplayOnResume(c.init.ProtocolVersion)
}

// Authenticate sends authenticate.
func (c *ClientConn) Authenticate(ctx context.Context, req AuthenticateRequest) error {
	return c.conn.Call(ctx, MethodAuthenticate, req, nil)
}

// NewSession sends session/new.
func (c *ClientConn) NewSession(ctx context.Context, req NewSessionRequest) (NewSessionResponse, error) {
	req.MCPServers = orEmpty(req.MCPServers)
	var resp NewSessionResponse
	if err := c.conn.Call(ctx, MethodSessionNew, req, &resp); err != nil {
		return resp, err
	}
	if resp.SessionID == "" {
		return resp, errors.New("acp: session/new returned an empty sessionId")
	}
	return resp, nil
}

// LoadSession sends v1 session/load. The history arrives as session/update
// before it returns.
func (c *ClientConn) LoadSession(ctx context.Context, req LoadSessionRequest) (LoadSessionResponse, error) {
	req.MCPServers = orEmpty(req.MCPServers)
	var resp LoadSessionResponse
	err := c.conn.Call(ctx, MethodSessionLoad, req, &resp)
	return resp, err
}

// ResumeSession sends session/resume. With ReplayFrom the history and then a
// replay_complete update arrive before it returns; ReplayFrom needs an agent
// that replays on resume (ReplayOnResume), or ErrReplayUnsupported is returned
// and nothing is sent.
func (c *ClientConn) ResumeSession(ctx context.Context, req ResumeSessionRequest) (ResumeSessionResponse, error) {
	var resp ResumeSessionResponse
	if req.ReplayFrom != nil && !c.ReplayOnResume() {
		return resp, ErrReplayUnsupported
	}
	err := c.conn.Call(ctx, MethodSessionResume, req, &resp)
	return resp, err
}

// ListSessions sends session/list.
func (c *ClientConn) ListSessions(ctx context.Context, req ListSessionsRequest) (ListSessionsResponse, error) {
	var resp ListSessionsResponse
	err := c.conn.Call(ctx, MethodSessionList, req, &resp)
	return resp, err
}

// CloseSession sends session/close.
func (c *ClientConn) CloseSession(ctx context.Context, sessionID string) error {
	return c.conn.Call(ctx, MethodSessionClose, CloseSessionRequest{SessionID: sessionID}, nil)
}

// Prompt sends session/prompt and waits for the turn to end. Updates arrive
// at the handler meanwhile.
func (c *ClientConn) Prompt(ctx context.Context, req PromptRequest) (PromptResponse, error) {
	var resp PromptResponse
	err := c.conn.Call(ctx, MethodSessionPrompt, req, &resp)
	return resp, err
}

// Cancel sends session/cancel for the session's turn in progress. The turn's
// Prompt then returns with stopReason "cancelled".
func (c *ClientConn) Cancel(ctx context.Context, sessionID string) error {
	return c.conn.Notify(ctx, MethodSessionCancel, CancelNotification{SessionID: sessionID})
}

// SetMode sends session/set_mode.
func (c *ClientConn) SetMode(ctx context.Context, sessionID, modeID string) error {
	return c.conn.Call(ctx, MethodSessionSetMode, SetModeRequest{SessionID: sessionID, ModeID: modeID}, nil)
}

// SetConfigOption sends session/set_config_option with a string or bool value.
func (c *ClientConn) SetConfigOption(ctx context.Context, sessionID, configID string, value any) (SetConfigOptionResponse, error) {
	req := SetConfigOptionRequest{SessionID: sessionID, ConfigID: configID}
	switch v := value.(type) {
	case string:
		req.Value, _ = json.Marshal(v)
	case bool:
		req.Value, _ = json.Marshal(v)
		req.Type = "boolean"
	default:
		return SetConfigOptionResponse{}, errors.New("acp: a config option value is a string or a bool")
	}
	var resp SetConfigOptionResponse
	err := c.conn.Call(ctx, MethodSessionSetConfig, req, &resp)
	return resp, err
}
