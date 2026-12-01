package acptest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	acp "github.com/hollis-labs/libs/agent/acp"
)

// The prompts EchoAgent recognises. Any other prompt is echoed back.
const (
	// PromptPermission runs a tool call that asks for permission once, then
	// ends the turn.
	PromptPermission = "use the tool"
	// PromptLong runs until the turn is cancelled.
	PromptLong = "work until cancelled"
)

// EchoExtension is the extension namespace EchoAgent advertises in its
// capability _meta, and EchoPingMethod its one extension method.
const (
	EchoExtension  = "example.acptest"
	EchoPingMethod = "_example.acptest/ping"
)

// EchoAgent is a fake ACP agent on acp.Server for tests. It keeps each session
// in a JSON file under Dir, so a new process over the same Dir can load or
// resume a session an earlier process created: the restart case. It serves
// every optional method: load, resume (with replay from the start), list,
// close, modes, a "model" config option and one extension method.
type EchoAgent struct {
	Dir string
	mu  sync.Mutex
}

type entry struct {
	Role string `json:"role"` // user, agent
	Text string `json:"text"`
}

type record struct {
	ID         string          `json:"id"`
	Cwd        string          `json:"cwd"`
	MCPServers []acp.MCPServer `json:"mcpServers"`
	Model      string          `json:"model"`
	Mode       string          `json:"mode"`
	History    []entry         `json:"history"`
	UpdatedAt  time.Time       `json:"updatedAt"`
}

var (
	_ acp.Agent              = (*EchoAgent)(nil)
	_ acp.SessionLoader      = (*EchoAgent)(nil)
	_ acp.SessionResumer     = (*EchoAgent)(nil)
	_ acp.SessionLister      = (*EchoAgent)(nil)
	_ acp.SessionCloser      = (*EchoAgent)(nil)
	_ acp.ModeSetter         = (*EchoAgent)(nil)
	_ acp.ConfigOptionSetter = (*EchoAgent)(nil)
	_ acp.ExtensionHandler   = (*EchoAgent)(nil)
)

// NewEchoServer returns an acp.Server for an EchoAgent over dir.
func NewEchoServer(dir string) *acp.Server {
	return acp.NewServer(&EchoAgent{Dir: dir}, acp.ServerOptions{
		Info:           &acp.Implementation{Name: "acptest-echo", Version: "0"},
		CapabilityMeta: acp.Meta{EchoExtension: json.RawMessage(`{"ping":true}`)},
		ResumeReplay:   true,
	})
}

// NewEchoServerV1 is NewEchoServer without ResumeReplay: a strict v1 agent,
// whose session/resume never replays.
func NewEchoServerV1(dir string) *acp.Server {
	return acp.NewServer(&EchoAgent{Dir: dir}, acp.ServerOptions{
		Info:           &acp.Implementation{Name: "acptest-echo-v1", Version: "0"},
		CapabilityMeta: acp.Meta{EchoExtension: json.RawMessage(`{"ping":true}`)},
	})
}

func (a *EchoAgent) path(id string) string { return filepath.Join(a.Dir, id+".json") }

func (a *EchoAgent) load(id string) (record, error) {
	b, err := os.ReadFile(a.path(id))
	if errors.Is(err, os.ErrNotExist) {
		return record{}, acp.ErrUnknownSession(id)
	}
	if err != nil {
		return record{}, err
	}
	var r record
	return r, json.Unmarshal(b, &r)
}

func (a *EchoAgent) save(r record) error {
	r.UpdatedAt = time.Now().UTC()
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tmp := a.path(r.ID) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.path(r.ID))
}

func (a *EchoAgent) update(id string, f func(*record)) (record, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r, err := a.load(id)
	if err != nil {
		return r, err
	}
	f(&r)
	return r, a.save(r)
}

func configOptions(r record) []acp.ConfigOption {
	cur, _ := json.Marshal(r.Model)
	return []acp.ConfigOption{{
		ID: "model", Name: "Model", Category: "model", Type: "select", CurrentValue: cur,
		Options: []acp.ConfigOptionValue{{Value: "small", Name: "Small"}, {Value: "large", Name: "Large"}},
	}}
}

func modes(r record) *acp.SessionModeState {
	return &acp.SessionModeState{CurrentModeID: r.Mode, AvailableModes: []acp.SessionMode{{ID: "ask", Name: "Ask"}, {ID: "code", Name: "Code"}}}
}

// NewSession implements acp.Agent.
func (a *EchoAgent) NewSession(_ context.Context, req acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	var b [8]byte
	_, _ = rand.Read(b[:])
	r := record{ID: "sess_" + hex.EncodeToString(b[:]), Cwd: req.Cwd, MCPServers: req.MCPServers, Model: "small", Mode: "ask"}
	a.mu.Lock()
	err := a.save(r)
	a.mu.Unlock()
	if err != nil {
		return acp.NewSessionResponse{}, err
	}
	return acp.NewSessionResponse{SessionID: r.ID, Modes: modes(r), ConfigOptions: configOptions(r)}, nil
}

func (a *EchoAgent) replay(ctx context.Context, s *acp.Session, r record) error {
	for _, e := range r.History {
		u := acp.AgentText(e.Text)
		if e.Role == "user" {
			u = acp.UserText(e.Text)
		}
		if err := s.Update(ctx, u); err != nil {
			return err
		}
	}
	return nil
}

func (a *EchoAgent) reattach(id, cwd string, servers []acp.MCPServer) (record, error) {
	return a.update(id, func(r *record) {
		r.Cwd, r.MCPServers = cwd, servers
	})
}

// LoadSession implements acp.SessionLoader: the whole history is replayed.
func (a *EchoAgent) LoadSession(ctx context.Context, s *acp.Session, req acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
	r, err := a.reattach(req.SessionID, req.Cwd, req.MCPServers)
	if err != nil {
		return acp.LoadSessionResponse{}, err
	}
	if err := a.replay(ctx, s, r); err != nil {
		return acp.LoadSessionResponse{}, err
	}
	return acp.LoadSessionResponse{Modes: modes(r), ConfigOptions: configOptions(r)}, nil
}

// ResumeSession implements acp.SessionResumer: history is replayed only when
// the client asked for it with replayFrom.
func (a *EchoAgent) ResumeSession(ctx context.Context, s *acp.Session, req acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	r, err := a.reattach(req.SessionID, req.Cwd, req.MCPServers)
	if err != nil {
		return acp.ResumeSessionResponse{}, err
	}
	if req.ReplayFrom != nil {
		if err := a.replay(ctx, s, r); err != nil {
			return acp.ResumeSessionResponse{}, err
		}
	}
	return acp.ResumeSessionResponse{Modes: modes(r), ConfigOptions: configOptions(r)}, nil
}

// ListSessions implements acp.SessionLister.
func (a *EchoAgent) ListSessions(_ context.Context, req acp.ListSessionsRequest) (acp.ListSessionsResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	names, err := filepath.Glob(filepath.Join(a.Dir, "*.json"))
	if err != nil {
		return acp.ListSessionsResponse{}, err
	}
	sort.Strings(names)
	var out acp.ListSessionsResponse
	for _, n := range names {
		r, err := a.load(strings.TrimSuffix(filepath.Base(n), ".json"))
		if err != nil {
			continue
		}
		if req.Cwd != "" && r.Cwd != req.Cwd {
			continue
		}
		title := ""
		if len(r.History) > 0 {
			title = r.History[0].Text
		}
		out.Sessions = append(out.Sessions, acp.SessionInfo{SessionID: r.ID, Cwd: r.Cwd, Title: title, UpdatedAt: r.UpdatedAt.Format(time.RFC3339)})
	}
	return out, nil
}

// CloseSession implements acp.SessionCloser. The session stays on disk and
// can be loaded or resumed again.
func (a *EchoAgent) CloseSession(context.Context, *acp.Session) error { return nil }

// SetMode implements acp.ModeSetter.
func (a *EchoAgent) SetMode(ctx context.Context, s *acp.Session, modeID string) error {
	if modeID != "ask" && modeID != "code" {
		return acp.ErrInvalidParams("unknown mode " + modeID)
	}
	if _, err := a.update(s.ID(), func(r *record) { r.Mode = modeID }); err != nil {
		return err
	}
	return s.Update(ctx, acp.CurrentMode(modeID))
}

// SetConfigOption implements acp.ConfigOptionSetter.
func (a *EchoAgent) SetConfigOption(_ context.Context, s *acp.Session, req acp.SetConfigOptionRequest) (acp.SetConfigOptionResponse, error) {
	var v string
	if req.ConfigID != "model" || json.Unmarshal(req.Value, &v) != nil || (v != "small" && v != "large") {
		return acp.SetConfigOptionResponse{}, acp.ErrInvalidParams(fmt.Sprintf("bad option %s=%s", req.ConfigID, req.Value))
	}
	r, err := a.update(s.ID(), func(r *record) { r.Model = v })
	if err != nil {
		return acp.SetConfigOptionResponse{}, err
	}
	return acp.SetConfigOptionResponse{ConfigOptions: configOptions(r)}, nil
}

// HandleExtension implements acp.ExtensionHandler: EchoPingMethod returns its
// params.
func (a *EchoAgent) HandleExtension(_ context.Context, method string, params json.RawMessage) (any, error) {
	if method != EchoPingMethod {
		return nil, acp.ErrMethodNotFound(method)
	}
	return map[string]json.RawMessage{"pong": params}, nil
}

// HandleExtensionNotification implements acp.ExtensionHandler.
func (a *EchoAgent) HandleExtensionNotification(context.Context, string, json.RawMessage) {}

// Prompt implements acp.Agent.
func (a *EchoAgent) Prompt(ctx context.Context, s *acp.Session, req acp.PromptRequest) (acp.PromptResponse, error) {
	text := acp.PromptText(req.Prompt)
	var reply string
	switch text {
	case PromptPermission:
		var err error
		if reply, err = a.tool(ctx, s); err != nil {
			return acp.PromptResponse{}, err
		}
	case PromptLong:
		if err := s.Update(ctx, acp.AgentThought("working")); err != nil {
			return acp.PromptResponse{}, err
		}
		select {
		case <-ctx.Done():
			reply = "stopped"
		case <-time.After(time.Minute):
			reply = "gave up waiting to be cancelled"
		}
	default:
		reply = "echo: " + text
		if err := s.Update(ctx, acp.AgentText("echo: ")); err != nil {
			return acp.PromptResponse{}, err
		}
		if err := s.Update(ctx, acp.AgentText(text)); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	if _, err := a.update(s.ID(), func(r *record) {
		r.History = append(r.History, entry{"user", text}, entry{"agent", reply})
	}); err != nil {
		return acp.PromptResponse{}, err
	}
	return acp.PromptResponse{StopReason: acp.StopEndTurn}, nil
}

func (a *EchoAgent) tool(ctx context.Context, s *acp.Session) (string, error) {
	call := acp.ToolCallUpdate{
		ToolCallID: "call_1", Title: "Run echo", Kind: "execute", Status: acp.ToolPending,
		RawInput: json.RawMessage(`{"command":"echo hi"}`),
	}
	if err := s.Update(ctx, acp.StartToolCall(call)); err != nil {
		return "", err
	}
	outcome, err := s.RequestPermission(ctx, call, nil)
	if err != nil {
		return "", err
	}
	done := acp.ToolCallUpdate{ToolCallID: call.ToolCallID}
	reply := "the tool was not allowed"
	if outcome.Allowed(nil) {
		done.Status, done.Content, done.RawOutput = acp.ToolCompleted, []acp.ToolCallContent{acp.TextToolContent("hi")}, json.RawMessage(`{"stdout":"hi\n"}`)
		reply = "the tool said hi"
	} else {
		done.Status = acp.ToolFailed
	}
	if err := s.Update(ctx, acp.UpdateToolCallFields(done)); err != nil {
		return "", err
	}
	return reply, s.Update(ctx, acp.AgentText(reply))
}
