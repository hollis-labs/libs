package acp

import (
	"bytes"
	"encoding/json"
	"errors"
)

// Protocol versions. ProtocolV1 is the stable protocol and the one this
// package negotiates by default. ProtocolV2 is the v2 Preview (2026-11-20); the
// package carries its session/resume replay (ReplayFrom, replay_complete) on
// v1's session/resume but does not yet serve v2 as a whole (see DESIGN.md).
const (
	ProtocolV1 = 1
	ProtocolV2 = 2
)

// Method names.
const (
	MethodInitialize        = "initialize"
	MethodAuthenticate      = "authenticate"
	MethodSessionNew        = "session/new"
	MethodSessionLoad       = "session/load"
	MethodSessionResume     = "session/resume"
	MethodSessionList       = "session/list"
	MethodSessionClose      = "session/close"
	MethodSessionPrompt     = "session/prompt"
	MethodSessionCancel     = "session/cancel"
	MethodSessionSetMode    = "session/set_mode"
	MethodSessionSetConfig  = "session/set_config_option"
	MethodSessionUpdate     = "session/update"
	MethodRequestPermission = "session/request_permission"
)

// Meta is ACP's _meta: free-form extension data, kept as raw JSON per key so
// a value round-trips unchanged. Extension keys should be reverse-DNS
// namespaced (for example "com.example.slots").
type Meta map[string]json.RawMessage

// Set encodes v under key, allocating the map as needed.
func (m *Meta) Set(key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if *m == nil {
		*m = Meta{}
	}
	(*m)[key] = b
	return nil
}

// Get decodes the value under key into v. It reports false when the key is
// absent.
func (m Meta) Get(key string, v any) (bool, error) {
	raw, ok := m[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, v)
}

// IsExtensionMethod reports whether method is an ACP extension method: one
// whose name begins with "_" (by convention "_" followed by a reverse-DNS
// name, such as "_com.example/slots").
func IsExtensionMethod(method string) bool { return len(method) > 1 && method[0] == '_' }

// Implementation names a peer in initialize.
type Implementation struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version"`
}

// FileSystemCapability is the client's v1 fs support.
type FileSystemCapability struct {
	ReadTextFile  bool `json:"readTextFile"`
	WriteTextFile bool `json:"writeTextFile"`
}

// ClientCapabilities are what the client offers the agent.
type ClientCapabilities struct {
	FS       FileSystemCapability `json:"fs"`
	Terminal bool                 `json:"terminal"`
	Meta     Meta                 `json:"_meta,omitempty"`
}

// PromptCapabilities are the content kinds a prompt may carry beyond text and
// resource links.
type PromptCapabilities struct {
	Image           bool `json:"image,omitempty"`
	Audio           bool `json:"audio,omitempty"`
	EmbeddedContext bool `json:"embeddedContext,omitempty"`
}

// MCPCapabilities are the MCP transports the agent accepts besides stdio.
type MCPCapabilities struct {
	HTTP bool `json:"http,omitempty"`
	SSE  bool `json:"sse,omitempty"`
}

// Capability is an optional capability advertised as an object: present
// (even empty) means supported. A nil *Capability is absent.
type Capability struct {
	Meta Meta `json:"_meta,omitempty"`
}

// SessionCapabilities advertise the optional session methods.
type SessionCapabilities struct {
	List   *Capability `json:"list,omitempty"`
	Close  *Capability `json:"close,omitempty"`
	Resume *Capability `json:"resume,omitempty"`
	Meta   Meta        `json:"_meta,omitempty"`
}

// MetaResumeReplay is the sessionCapabilities.resume._meta key under which an
// agent serving v1 says it honours replayFrom on session/resume. replayFrom is
// v2's; a v1 resume MUST NOT replay, so on a v1 connection replay is in play
// only when the agent advertises this. Its value is a ResumeReplay.
const MetaResumeReplay = "com.github.hollis-labs.acp/replay"

// ResumeReplay is the value under MetaResumeReplay: the replayFrom types the
// agent serves.
type ResumeReplay struct {
	Cursors []string `json:"cursors"`
}

// ReplayOnResume reports whether session/resume honours replayFrom on a
// connection that negotiated protocol version: always from v2, and on v1 only
// when the agent advertises resume with MetaResumeReplay.
func (c AgentCapabilities) ReplayOnResume(version int) bool {
	r := c.SessionCapabilities.Resume
	if r == nil {
		return false
	}
	if version >= ProtocolV2 {
		return true
	}
	_, ok := r.Meta[MetaResumeReplay]
	return ok
}

// AgentCapabilities are what the agent offers the client. Meta is where an
// agent advertises extension capabilities (reverse-DNS keys).
type AgentCapabilities struct {
	LoadSession         bool                `json:"loadSession"`
	PromptCapabilities  PromptCapabilities  `json:"promptCapabilities"`
	MCPCapabilities     MCPCapabilities     `json:"mcpCapabilities"`
	SessionCapabilities SessionCapabilities `json:"sessionCapabilities"`
	Meta                Meta                `json:"_meta,omitempty"`
}

// AuthMethod is one authentication choice an agent advertises.
type AuthMethod struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Type        string `json:"type,omitempty"`
	Meta        Meta   `json:"_meta,omitempty"`
}

// InitializeRequest opens the connection.
type InitializeRequest struct {
	ProtocolVersion    int                `json:"protocolVersion"`
	ClientCapabilities ClientCapabilities `json:"clientCapabilities"`
	ClientInfo         *Implementation    `json:"clientInfo,omitempty"`
	Meta               Meta               `json:"_meta,omitempty"`
}

// InitializeResponse is the agent's answer to initialize.
type InitializeResponse struct {
	ProtocolVersion   int               `json:"protocolVersion"`
	AgentCapabilities AgentCapabilities `json:"agentCapabilities"`
	AuthMethods       []AuthMethod      `json:"authMethods"`
	AgentInfo         *Implementation   `json:"agentInfo,omitempty"`
	Meta              Meta              `json:"_meta,omitempty"`
}

// AuthenticateRequest selects an advertised auth method.
type AuthenticateRequest struct {
	MethodID string `json:"methodId"`
	Meta     Meta   `json:"_meta,omitempty"`
}

// NameValue is one header or environment entry of an MCP server.
type NameValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// MCP server transport types. A stdio server has Type "" (v1's shape, with no
// type field) or MCPStdio (v2 requires it; v1 allows it); either is stdio.
const (
	MCPStdio = "stdio"
	MCPHTTP  = "http"
	MCPSSE   = "sse"
)

// MCPServer is one MCP server the client hands an agent for a session. Type is
// "" or "stdio" for a stdio server (Command, Args, Env) and "http" or "sse" for
// a remote server (URL, Headers). Type is kept as received and written back as
// it is, so a v1 server stays untyped and a v2 one keeps "type":"stdio"; both
// shapes are valid v1. The JSON shape is ACP's: args, env and headers are
// always arrays.
type MCPServer struct {
	Type    string      `json:"type,omitempty"`
	Name    string      `json:"name"`
	Command string      `json:"command,omitempty"`
	Args    []string    `json:"args,omitempty"`
	Env     []NameValue `json:"env,omitempty"`
	URL     string      `json:"url,omitempty"`
	Headers []NameValue `json:"headers,omitempty"`
	Meta    Meta        `json:"_meta,omitempty"`
}

// MarshalJSON writes the shape ACP requires: a stdio server always carries
// args and env, a remote one always carries headers.
func (s MCPServer) MarshalJSON() ([]byte, error) {
	if s.IsStdio() {
		w := struct {
			Type    string      `json:"type,omitempty"`
			Name    string      `json:"name"`
			Command string      `json:"command"`
			Args    []string    `json:"args"`
			Env     []NameValue `json:"env"`
			Meta    Meta        `json:"_meta,omitempty"`
		}{s.Type, s.Name, s.Command, orEmpty(s.Args), orEmpty(s.Env), s.Meta}
		return json.Marshal(w)
	}
	w := struct {
		Type    string      `json:"type"`
		Name    string      `json:"name"`
		URL     string      `json:"url"`
		Headers []NameValue `json:"headers"`
		Meta    Meta        `json:"_meta,omitempty"`
	}{s.Type, s.Name, s.URL, orEmpty(s.Headers), s.Meta}
	return json.Marshal(w)
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// IsStdio reports whether the server is a stdio server: Type "" or "stdio".
func (s MCPServer) IsStdio() bool { return s.Type == "" || s.Type == MCPStdio }

// Validate checks one server: a name, and the fields of its transport.
func (s MCPServer) Validate() error {
	switch {
	case s.Name == "":
		return errors.New("mcp server without a name")
	case s.IsStdio() && s.Command == "":
		return errors.New("stdio mcp server " + s.Name + " without a command")
	case s.IsStdio():
	case s.Type != MCPHTTP && s.Type != MCPSSE:
		return errors.New("mcp server " + s.Name + " has unknown type " + s.Type)
	case s.URL == "":
		return errors.New("mcp server " + s.Name + " without a url")
	}
	return nil
}

// SessionModeState is the mode list a session offers.
type SessionModeState struct {
	CurrentModeID  string        `json:"currentModeId"`
	AvailableModes []SessionMode `json:"availableModes"`
}

// SessionMode is one mode.
type SessionMode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ConfigOptionValue is one value of a select config option.
type ConfigOptionValue struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ConfigOption is one session config option. Type is "select" (CurrentValue is
// a string, Options lists the choices) or "boolean" (CurrentValue is a bool).
type ConfigOption struct {
	ID           string              `json:"id"`
	Name         string              `json:"name"`
	Description  string              `json:"description,omitempty"`
	Category     string              `json:"category,omitempty"`
	Type         string              `json:"type"`
	CurrentValue json.RawMessage     `json:"currentValue"`
	Options      []ConfigOptionValue `json:"options,omitempty"`
	Meta         Meta                `json:"_meta,omitempty"`
}

// NewSessionRequest creates a session.
type NewSessionRequest struct {
	Cwd        string      `json:"cwd"`
	MCPServers []MCPServer `json:"mcpServers"`
	Meta       Meta        `json:"_meta,omitempty"`
}

// NewSessionResponse names the new session.
type NewSessionResponse struct {
	SessionID     string            `json:"sessionId"`
	Modes         *SessionModeState `json:"modes,omitempty"`
	ConfigOptions []ConfigOption    `json:"configOptions,omitempty"`
	Meta          Meta              `json:"_meta,omitempty"`
}

// LoadSessionRequest is v1's session/load: the agent replays the session's
// history as session/update before it answers. v2 removes it in favour of
// session/resume with ReplayFrom.
type LoadSessionRequest struct {
	SessionID  string      `json:"sessionId"`
	Cwd        string      `json:"cwd"`
	MCPServers []MCPServer `json:"mcpServers"`
	Meta       Meta        `json:"_meta,omitempty"`
}

// LoadSessionResponse answers session/load.
type LoadSessionResponse struct {
	Modes         *SessionModeState `json:"modes,omitempty"`
	ConfigOptions []ConfigOption    `json:"configOptions,omitempty"`
	Meta          Meta              `json:"_meta,omitempty"`
}

// ReplayFromStart replays the whole retained history.
const ReplayFromStart = "start"

// ReplayFrom is v2's replay cursor on session/resume: a tagged union whose only
// defined variant is {"type":"start"}. Other variants are kept whole in Raw so
// a newer cursor type reaches the agent, which rejects what it does not serve.
type ReplayFrom struct {
	Type string
	Raw  json.RawMessage
}

// MarshalJSON implements json.Marshaler.
func (r ReplayFrom) MarshalJSON() ([]byte, error) {
	if len(r.Raw) > 0 {
		return r.Raw, nil
	}
	return json.Marshal(struct {
		Type string `json:"type"`
	}{r.Type})
}

// UnmarshalJSON implements json.Unmarshaler.
func (r *ReplayFrom) UnmarshalJSON(b []byte) error {
	var w struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	if w.Type == "" {
		return errors.New("replayFrom without a type")
	}
	r.Type, r.Raw = w.Type, append(json.RawMessage(nil), bytes.TrimSpace(b)...)
	return nil
}

// ResumeSessionRequest reattaches to a session. Without ReplayFrom no history
// is sent (v1 behaviour). With ReplayFrom (v2) the agent replays history from
// the cursor, then a replay_complete update, before it answers.
type ResumeSessionRequest struct {
	SessionID  string      `json:"sessionId"`
	Cwd        string      `json:"cwd"`
	MCPServers []MCPServer `json:"mcpServers,omitempty"`
	ReplayFrom *ReplayFrom `json:"replayFrom,omitempty"`
	Meta       Meta        `json:"_meta,omitempty"`
}

// ResumeSessionResponse answers session/resume.
type ResumeSessionResponse struct {
	Modes         *SessionModeState `json:"modes,omitempty"`
	ConfigOptions []ConfigOption    `json:"configOptions,omitempty"`
	Meta          Meta              `json:"_meta,omitempty"`
}

// ListSessionsRequest lists sessions, optionally for one cwd, a page at a time.
type ListSessionsRequest struct {
	Cwd    string `json:"cwd,omitempty"`
	Cursor string `json:"cursor,omitempty"`
	Meta   Meta   `json:"_meta,omitempty"`
}

// SessionInfo describes one listed session.
type SessionInfo struct {
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd"`
	Title     string `json:"title,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	Meta      Meta   `json:"_meta,omitempty"`
}

// ListSessionsResponse is one page of sessions.
type ListSessionsResponse struct {
	Sessions   []SessionInfo `json:"sessions"`
	NextCursor string        `json:"nextCursor,omitempty"`
	Meta       Meta          `json:"_meta,omitempty"`
}

// CloseSessionRequest ends a session on the agent.
type CloseSessionRequest struct {
	SessionID string `json:"sessionId"`
	Meta      Meta   `json:"_meta,omitempty"`
}

// ContentBlock is one piece of prompt or message content. Text blocks set
// Text; other kinds (image, audio, resource, resource_link) keep their fields
// in Raw, which is written back unchanged.
type ContentBlock struct {
	Type string
	Text string
	Raw  json.RawMessage
}

// TextBlock returns a text content block.
func TextBlock(text string) ContentBlock { return ContentBlock{Type: "text", Text: text} }

// MarshalJSON implements json.Marshaler.
func (c ContentBlock) MarshalJSON() ([]byte, error) {
	if len(c.Raw) > 0 {
		return c.Raw, nil
	}
	return json.Marshal(struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{c.Type, c.Text})
}

// UnmarshalJSON implements json.Unmarshaler.
func (c *ContentBlock) UnmarshalJSON(b []byte) error {
	var w struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	if w.Type == "" {
		return errors.New("content block without a type")
	}
	c.Type, c.Text, c.Raw = w.Type, w.Text, nil
	if w.Type != "text" {
		c.Raw = append(json.RawMessage(nil), bytes.TrimSpace(b)...)
	}
	return nil
}

// PromptText joins the text blocks of a prompt.
func PromptText(blocks []ContentBlock) string {
	var b bytes.Buffer
	for _, c := range blocks {
		if c.Type == "text" {
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

// PromptRequest is one user turn.
type PromptRequest struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
	Meta      Meta           `json:"_meta,omitempty"`
}

// StopReason is why a turn ended.
type StopReason string

// The stop reasons.
const (
	StopEndTurn         StopReason = "end_turn"
	StopMaxTokens       StopReason = "max_tokens"
	StopMaxTurnRequests StopReason = "max_turn_requests"
	StopRefusal         StopReason = "refusal"
	StopCancelled       StopReason = "cancelled" //nolint:misspell // ACP's wire value
)

// PromptResponse ends a turn.
type PromptResponse struct {
	StopReason StopReason `json:"stopReason"`
	Meta       Meta       `json:"_meta,omitempty"`
}

// CancelNotification is session/cancel: stop the session's turn in progress.
type CancelNotification struct {
	SessionID string `json:"sessionId"`
	Meta      Meta   `json:"_meta,omitempty"`
}

// SetModeRequest switches the session's mode.
type SetModeRequest struct {
	SessionID string `json:"sessionId"`
	ModeID    string `json:"modeId"`
	Meta      Meta   `json:"_meta,omitempty"`
}

// SetConfigOptionRequest sets one config option. Value is a JSON string (a
// select value id) or a JSON bool, in which case Type is "boolean".
type SetConfigOptionRequest struct {
	SessionID string          `json:"sessionId"`
	ConfigID  string          `json:"configId"`
	Value     json.RawMessage `json:"value"`
	Type      string          `json:"type,omitempty"`
	Meta      Meta            `json:"_meta,omitempty"`
}

// SetConfigOptionResponse returns the session's options after the change.
type SetConfigOptionResponse struct {
	ConfigOptions []ConfigOption `json:"configOptions"`
	Meta          Meta           `json:"_meta,omitempty"`
}

// PermissionOptionKind is the kind of a permission option.
type PermissionOptionKind string

// The v1 permission option kinds.
const (
	PermissionAllowOnce    PermissionOptionKind = "allow_once"
	PermissionAllowAlways  PermissionOptionKind = "allow_always"
	PermissionRejectOnce   PermissionOptionKind = "reject_once"
	PermissionRejectAlways PermissionOptionKind = "reject_always"
)

// PermissionOption is one choice offered in a permission request.
type PermissionOption struct {
	OptionID string               `json:"optionId"`
	Name     string               `json:"name"`
	Kind     PermissionOptionKind `json:"kind"`
	Meta     Meta                 `json:"_meta,omitempty"`
}

// DefaultPermissionOptions are allow once, allow always, reject once.
func DefaultPermissionOptions() []PermissionOption {
	return []PermissionOption{
		{OptionID: "allow_once", Name: "Allow once", Kind: PermissionAllowOnce},
		{OptionID: "allow_always", Name: "Allow always", Kind: PermissionAllowAlways},
		{OptionID: "reject_once", Name: "Reject", Kind: PermissionRejectOnce},
	}
}

// RequestPermissionRequest asks the client to approve a tool call.
type RequestPermissionRequest struct {
	SessionID string             `json:"sessionId"`
	ToolCall  ToolCallUpdate     `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
	Meta      Meta               `json:"_meta,omitempty"`
}

// The permission outcomes.
const (
	OutcomeSelected  = "selected"
	OutcomeCancelled = "cancelled" //nolint:misspell // ACP's wire value
)

// PermissionOutcome is the client's answer: selected with an OptionID, or
// cancelled (the turn was cancelled before an answer).
type PermissionOutcome struct {
	Outcome  string `json:"outcome"`
	OptionID string `json:"optionId,omitempty"`
}

// RequestPermissionResponse answers a permission request.
type RequestPermissionResponse struct {
	Outcome PermissionOutcome `json:"outcome"`
	Meta    Meta              `json:"_meta,omitempty"`
}

// Selected returns the answer selecting optionID.
func Selected(optionID string) RequestPermissionResponse {
	return RequestPermissionResponse{Outcome: PermissionOutcome{Outcome: OutcomeSelected, OptionID: optionID}}
}

// Cancelled returns the cancelled answer.
func Cancelled() RequestPermissionResponse {
	return RequestPermissionResponse{Outcome: PermissionOutcome{Outcome: OutcomeCancelled}}
}
