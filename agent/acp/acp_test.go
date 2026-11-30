package acp_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	acp "github.com/hollis-labs/libs/agent/acp"
	"github.com/hollis-labs/libs/agent/acp/acptest"
)

// pipe connects an agent Server and a ClientConn in process.
func pipe(t *testing.T, srv *acp.Server, h acp.ClientHandler, opts acp.ConnOptions) *acp.ClientConn {
	t.Helper()
	ar, cw := io.Pipe()
	cr, aw := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- srv.Serve(context.Background(), acp.NewStdioTransport(ar, aw)) }()
	c := acp.NewClientConn(acp.NewStdioTransport(cr, cw), h, opts)
	t.Cleanup(func() {
		_ = c.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("Serve did not return")
		}
	})
	return c
}

type client struct {
	mu      sync.Mutex
	updates []acp.SessionNotification
	allow   bool
	asked   chan acp.RequestPermissionRequest
}

func (c *client) SessionUpdate(_ context.Context, n acp.SessionNotification) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.updates = append(c.updates, n)
}

func (c *client) RequestPermission(ctx context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	if c.asked != nil {
		c.asked <- req
		<-ctx.Done()
		return acp.Cancelled(), nil
	}
	if c.allow {
		return acp.Selected("allow_once"), nil
	}
	return acp.Selected("reject_once"), nil
}

func (c *client) take() []acp.SessionNotification {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := c.updates
	c.updates = nil
	return u
}

func kinds(ns []acp.SessionNotification) string {
	var k []string
	for _, n := range ns {
		k = append(k, n.Update.Kind)
	}
	return strings.Join(k, ",")
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestServerLifecycle(t *testing.T) {
	store := t.TempDir()
	h := &client{allow: true}
	c := pipe(t, acptest.NewEchoServer(store), h, acp.ConnOptions{})
	cx := ctx(t)

	if _, err := c.NewSession(cx, acp.NewSessionRequest{Cwd: "/tmp"}); err == nil {
		t.Fatal("session/new before initialize succeeded")
	}
	init, err := c.Initialize(cx, acp.InitializeRequest{})
	if err != nil {
		t.Fatal(err)
	}
	caps := init.AgentCapabilities
	if init.ProtocolVersion != acp.ProtocolV1 || !caps.LoadSession || caps.SessionCapabilities.List == nil ||
		caps.SessionCapabilities.Close == nil || caps.SessionCapabilities.Resume == nil {
		t.Fatalf("initialize = %+v", init)
	}
	if _, ok := caps.Meta[acptest.EchoExtension]; !ok {
		t.Errorf("capability _meta lacks the extension: %v", caps.Meta)
	}

	cwd := t.TempDir()
	if _, err := c.NewSession(cx, acp.NewSessionRequest{Cwd: "relative"}); !isCode(err, acp.CodeInvalidParams) {
		t.Errorf("relative cwd: %v", err)
	}
	if _, err := c.NewSession(cx, acp.NewSessionRequest{Cwd: cwd, MCPServers: []acp.MCPServer{{Name: "x"}}}); !isCode(err, acp.CodeInvalidParams) {
		t.Errorf("mcp server without a command: %v", err)
	}
	sess, err := c.NewSession(cx, acp.NewSessionRequest{Cwd: cwd, MCPServers: []acp.MCPServer{{Name: "notes", Command: "notes-mcp"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.ConfigOptions) != 1 || sess.Modes == nil {
		t.Errorf("session/new = %+v", sess)
	}
	id := sess.SessionID

	resp, err := c.Prompt(cx, acp.PromptRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock("hi")}})
	if err != nil || resp.StopReason != acp.StopEndTurn {
		t.Fatalf("prompt = %+v, %v", resp, err)
	}
	// Updates are delivered before the response.
	if got := kinds(h.take()); got != "agent_message_chunk,agent_message_chunk" {
		t.Errorf("updates = %s", got)
	}

	resp, err = c.Prompt(cx, acp.PromptRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock(acptest.PromptPermission)}})
	if err != nil || resp.StopReason != acp.StopEndTurn {
		t.Fatalf("permission prompt = %+v, %v", resp, err)
	}
	ups := h.take()
	if got := kinds(ups); got != "tool_call,tool_call_update,agent_message_chunk" {
		t.Errorf("updates = %s", got)
	}
	if ups[1].Update.ToolCall.Status != acp.ToolCompleted || ups[2].Update.Content.Text != "the tool said hi" {
		t.Errorf("allowed tool: %+v / %+v", ups[1].Update.ToolCall, ups[2].Update.Content)
	}

	opts, err := c.SetConfigOption(cx, id, "model", "large")
	if err != nil || string(opts.ConfigOptions[0].CurrentValue) != `"large"` {
		t.Errorf("set_config_option = %+v, %v", opts, err)
	}
	if _, err := c.SetConfigOption(cx, id, "model", "huge"); !isCode(err, acp.CodeInvalidParams) {
		t.Errorf("bad option: %v", err)
	}
	if err := c.SetMode(cx, id, "code"); err != nil {
		t.Errorf("set_mode: %v", err)
	}
	if got := kinds(h.take()); got != "current_mode_update" {
		t.Errorf("set_mode updates = %s", got)
	}

	list, err := c.ListSessions(cx, acp.ListSessionsRequest{Cwd: cwd})
	if err != nil || len(list.Sessions) != 1 || list.Sessions[0].SessionID != id || list.Sessions[0].Title != "hi" {
		t.Errorf("session/list = %+v, %v", list, err)
	}

	var pong map[string]json.RawMessage
	if err := c.Conn().Call(cx, acptest.EchoPingMethod, map[string]int{"n": 1}, &pong); err != nil || string(pong["pong"]) != `{"n":1}` {
		t.Errorf("extension call = %s, %v", pong["pong"], err)
	}
	if err := c.Conn().Call(cx, "_example.acptest/nope", nil, nil); !isCode(err, acp.CodeMethodNotFound) {
		t.Errorf("unknown extension: %v", err)
	}
	if err := c.Conn().Call(cx, "session/unknown", nil, nil); !isCode(err, acp.CodeMethodNotFound) {
		t.Errorf("unknown method: %v", err)
	}

	if err := c.CloseSession(cx, id); err != nil {
		t.Fatal(err)
	}
	_, err = c.Prompt(cx, acp.PromptRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock("x")}})
	var rerr *acp.Error
	if !errors.As(err, &rerr) || rerr.Code != acp.CodeResourceNotFound || string(rerr.Data) != `{"sessionId":"`+id+`"}` {
		t.Errorf("prompt on a closed session: %v", err)
	}

	// v1 load replays the history.
	if _, err := c.LoadSession(cx, acp.LoadSessionRequest{SessionID: id, Cwd: cwd}); err != nil {
		t.Fatal(err)
	}
	if got := kinds(h.take()); got != "user_message_chunk,agent_message_chunk,user_message_chunk,agent_message_chunk" {
		t.Errorf("load replay = %s", got)
	}
	// resume without replayFrom sends no history (v1).
	if _, err := c.ResumeSession(cx, acp.ResumeSessionRequest{SessionID: id, Cwd: cwd}); err != nil {
		t.Fatal(err)
	}
	if got := kinds(h.take()); got != "" {
		t.Errorf("resume without replayFrom sent %s", got)
	}
	// resume with replayFrom replays, then replay_complete (v2).
	if _, err := c.ResumeSession(cx, acp.ResumeSessionRequest{SessionID: id, Cwd: cwd, ReplayFrom: &acp.ReplayFrom{Type: acp.ReplayFromStart}}); err != nil {
		t.Fatal(err)
	}
	if got := kinds(h.take()); got != "user_message_chunk,agent_message_chunk,user_message_chunk,agent_message_chunk,replay_complete" {
		t.Errorf("resume replay = %s", got)
	}
	var other acp.ReplayFrom
	if err := json.Unmarshal([]byte(`{"type":"cursor","cursorId":"c1"}`), &other); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ResumeSession(cx, acp.ResumeSessionRequest{SessionID: id, Cwd: cwd, ReplayFrom: &other}); !isCode(err, acp.CodeInvalidParams) {
		t.Errorf("unknown replay cursor: %v", err)
	}
	if _, err := c.ResumeSession(cx, acp.ResumeSessionRequest{SessionID: "sess_missing", Cwd: cwd}); !isCode(err, acp.CodeResourceNotFound) {
		t.Errorf("resume of an unknown session: %v", err)
	}
}

func isCode(err error, code int) bool {
	var e *acp.Error
	return errors.As(err, &e) && e.Code == code
}

func TestCancelEndsTurnAndPendingPermission(t *testing.T) {
	h := &client{}
	c := pipe(t, acptest.NewEchoServer(t.TempDir()), h, acp.ConnOptions{})
	cx := ctx(t)
	if _, err := c.Initialize(cx, acp.InitializeRequest{}); err != nil {
		t.Fatal(err)
	}
	sess, err := c.NewSession(cx, acp.NewSessionRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}

	// A long turn: cancel once it has started.
	got := make(chan acp.PromptResponse, 1)
	go func() {
		resp, err := c.Prompt(cx, acp.PromptRequest{SessionID: sess.SessionID, Prompt: []acp.ContentBlock{acp.TextBlock(acptest.PromptLong)}})
		if err != nil {
			t.Error(err)
		}
		got <- resp
	}()
	for len(h.take()) == 0 {
		time.Sleep(time.Millisecond)
	}
	// A second prompt during the turn is held, not rejected (v2 forbids
	// rejecting it); the cancel that follows it drops it with -32800.
	second, err := c.Conn().Send(acp.MethodSessionPrompt, acp.PromptRequest{SessionID: sess.SessionID, Prompt: []acp.ContentBlock{acp.TextBlock("x")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Cancel(cx, sess.SessionID); err != nil {
		t.Fatal(err)
	}
	if resp := <-got; resp.StopReason != acp.StopCancelled {
		t.Errorf("cancelled turn stopReason = %q", resp.StopReason)
	}
	var held acp.PromptResponse
	if err := second.Wait(cx, &held); !isCode(err, acp.CodeRequestCancelled) {
		t.Errorf("held second prompt = %+v, %v; want -32800", held, err)
	}

	// A turn waiting on a permission answer: cancel ends it too.
	h.asked = make(chan acp.RequestPermissionRequest, 1)
	go func() {
		resp, err := c.Prompt(cx, acp.PromptRequest{SessionID: sess.SessionID, Prompt: []acp.ContentBlock{acp.TextBlock(acptest.PromptPermission)}})
		if err != nil {
			t.Error(err)
		}
		got <- resp
	}()
	req := <-h.asked
	if req.ToolCall.ToolCallID != "call_1" || len(req.Options) != 3 || string(req.ToolCall.RawInput) != `{"command":"echo hi"}` {
		t.Errorf("permission request = %+v", req)
	}
	if err := c.Cancel(cx, sess.SessionID); err != nil {
		t.Fatal(err)
	}
	if resp := <-got; resp.StopReason != acp.StopCancelled {
		t.Errorf("cancelled permission turn stopReason = %q", resp.StopReason)
	}
}

func TestDeniedPermission(t *testing.T) {
	h := &client{allow: false}
	c := pipe(t, acptest.NewEchoServer(t.TempDir()), h, acp.ConnOptions{})
	cx := ctx(t)
	if _, err := c.Initialize(cx, acp.InitializeRequest{}); err != nil {
		t.Fatal(err)
	}
	sess, err := c.NewSession(cx, acp.NewSessionRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Prompt(cx, acp.PromptRequest{SessionID: sess.SessionID, Prompt: []acp.ContentBlock{acp.TextBlock(acptest.PromptPermission)}}); err != nil {
		t.Fatal(err)
	}
	ups := h.take()
	if ups[1].Update.ToolCall.Status != acp.ToolFailed {
		t.Errorf("denied tool status = %q", ups[1].Update.ToolCall.Status)
	}
}

func TestObserveSeesWireOrder(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	obs := func(dir acp.Direction, frame []byte) {
		f, err := acp.DecodeFrame(frame)
		if err != nil {
			t.Errorf("observed an undecodable frame %s", frame)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		name := f.Method
		if f.Kind == acp.FrameResponse {
			name = "response"
		}
		seen = append(seen, dir.String()+":"+name)
	}
	c := pipe(t, acptest.NewEchoServer(t.TempDir()), &client{}, acp.ConnOptions{Observe: obs})
	cx := ctx(t)
	if _, err := c.Initialize(cx, acp.InitializeRequest{}); err != nil {
		t.Fatal(err)
	}
	sess, err := c.NewSession(cx, acp.NewSessionRequest{Cwd: filepath.Join(t.TempDir())})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Prompt(cx, acp.PromptRequest{SessionID: sess.SessionID, Prompt: []acp.ContentBlock{acp.TextBlock("a")}}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := "out:initialize in:response out:session/new in:response out:session/prompt in:session/update in:session/update in:response"
	if got := strings.Join(seen, " "); got != want {
		t.Errorf("observed\n %s\nwant\n %s", got, want)
	}
}

func TestMalformedFramesAreAnsweredOrDropped(t *testing.T) {
	ar, cw := io.Pipe()
	cr, aw := io.Pipe()
	var errs []error
	var mu sync.Mutex
	srv := acp.NewServer(&acptest.EchoAgent{Dir: t.TempDir()}, acp.ServerOptions{Conn: acp.ConnOptions{OnError: func(err error) {
		mu.Lock()
		errs = append(errs, err)
		mu.Unlock()
	}}})
	done := make(chan error, 1)
	go func() { done <- srv.Serve(context.Background(), acp.NewStdioTransport(ar, aw)) }()
	client := acp.NewStdioTransport(cr, cw)
	lines := []string{
		`not json`,
		`[1,2]`,
		`{"jsonrpc":"1.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":7,"method":"initialize","params":"x"}`,
		`{"jsonrpc":"2.0","id":99,"result":{}}`,
		`{"jsonrpc":"2.0","id":8,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{"fs":{"readTextFile":false,"writeTextFile":false},"terminal":false}}}`,
	}
	go func() { // io.Pipe is synchronous: write while the answers are read
		for _, line := range lines {
			if err := client.WriteFrame([]byte(line)); err != nil {
				t.Error(err)
			}
		}
	}()
	var got []acp.Frame
	for len(got) < 3 {
		data, err := client.ReadFrame()
		if err != nil {
			t.Fatal(err)
		}
		f, err := acp.DecodeFrame(data)
		if err != nil {
			t.Fatalf("server wrote %s: %v", data, err)
		}
		got = append(got, f)
	}
	// A request that can still be identified is answered; the rest are dropped.
	for i, id := range []string{"1", "7"} {
		if got[i].ID.String() != id || got[i].Error == nil || got[i].Error.Code != acp.CodeInvalidRequest {
			t.Errorf("answer %d = %+v, want invalid request for id %s", i, got[i], id)
		}
	}
	if got[2].ID.String() != "8" || got[2].Error != nil {
		t.Errorf("initialize = %+v", got[2])
	}
	_ = client.Close()
	if err := <-done; err != nil {
		t.Errorf("Serve: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(errs) != 5 {
		t.Errorf("reported %d protocol errors, want 5: %v", len(errs), errs)
	}
}

func TestWireShapes(t *testing.T) {
	for _, tc := range []struct {
		name string
		v    any
		want string
	}{
		{"stdio mcp", acp.MCPServer{Name: "a", Command: "c"}, `{"name":"a","command":"c","args":[],"env":[]}`},
		{"typed stdio mcp", acp.MCPServer{Type: "stdio", Name: "a", Command: "c"}, `{"type":"stdio","name":"a","command":"c","args":[],"env":[]}`},
		{"implementation", acp.Implementation{Name: "a"}, `{"name":"a","version":""}`},
		{"http mcp", acp.MCPServer{Type: "http", Name: "a", URL: "u"}, `{"type":"http","name":"a","url":"u","headers":[]}`},
		{"text chunk", acp.AgentText("hi"), `{"content":{"type":"text","text":"hi"},"sessionUpdate":"agent_message_chunk"}`},
		{"tool call", acp.StartToolCall(acp.ToolCallUpdate{ToolCallID: "c", Title: "Run", Status: "pending", RawInput: json.RawMessage(`{"a":1}`)}),
			`{"rawInput":{"a":1},"sessionUpdate":"tool_call","status":"pending","title":"Run","toolCallId":"c"}`},
		// title is required on tool_call, so it is written even when empty.
		{"tool call without title", acp.StartToolCall(acp.ToolCallUpdate{ToolCallID: "c"}),
			`{"sessionUpdate":"tool_call","title":"","toolCallId":"c"}`},
		{"tool call update", acp.UpdateToolCallFields(acp.ToolCallUpdate{ToolCallID: "c", Status: "completed"}),
			`{"sessionUpdate":"tool_call_update","status":"completed","toolCallId":"c"}`},
		{"replay complete", acp.SessionUpdate{Kind: acp.UpdateReplayComplete}, `{"sessionUpdate":"replay_complete"}`},
		{"replayFrom", acp.ResumeSessionRequest{SessionID: "s", Cwd: "/w", ReplayFrom: &acp.ReplayFrom{Type: "start"}}, `{"sessionId":"s","cwd":"/w","replayFrom":{"type":"start"}}`},
		{"selected", acp.Selected("o"), `{"outcome":{"outcome":"selected","optionId":"o"}}`},
		{"cancelled", acp.Cancelled(), `{"outcome":{"outcome":"cancelled"}}`},
		{"image block", acp.ContentBlock{Type: "image", Raw: json.RawMessage(`{"type":"image","data":"x","mimeType":"image/png"}`)}, `{"type":"image","data":"x","mimeType":"image/png"}`},
	} {
		b, err := json.Marshal(tc.v)
		if err != nil || string(b) != tc.want {
			t.Errorf("%s: %s, %v\nwant %s", tc.name, b, err, tc.want)
		}
	}
	// An update this package does not model round-trips unchanged.
	raw := `{"sessionUpdate":"usage_update","used":5,"size":10}`
	var u acp.SessionUpdate
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(u); string(b) != raw {
		t.Errorf("unknown update round trip = %s", b)
	}
}

func TestStdioTransportLimits(t *testing.T) {
	long := strings.Repeat("x", acp.MaxFrameBytes+1)
	tr := acp.NewStdioTransport(strings.NewReader("\n\n{\"a\":1}\r\n"+long+"\n"), io.Discard)
	f, err := tr.ReadFrame()
	if err != nil || string(f) != `{"a":1}` {
		t.Fatalf("first frame = %q, %v", f, err)
	}
	if _, err := tr.ReadFrame(); !errors.Is(err, acp.ErrFrameTooLarge) {
		t.Errorf("oversized frame: %v", err)
	}
	if err := tr.WriteFrame([]byte("a\nb")); err == nil {
		t.Error("a frame with a newline was written")
	}
}

// Regression (#190 review): "title" on tool_call and tool_call_update was
// decoded into the session_info_update field and lost.
func TestToolCallTitleRoundTrip(t *testing.T) {
	for _, raw := range []string{
		`{"kind":"read","sessionUpdate":"tool_call","status":"pending","title":"Read file","toolCallId":"c1"}`,
		`{"sessionUpdate":"tool_call_update","title":"Read file","toolCallId":"c1"}`,
	} {
		var u acp.SessionUpdate
		if err := json.Unmarshal([]byte(raw), &u); err != nil {
			t.Fatal(err)
		}
		if u.ToolCall.Title != "Read file" || u.Title != "" {
			t.Errorf("%s: ToolCall.Title = %q, Title = %q", raw, u.ToolCall.Title, u.Title)
		}
		if b, err := json.Marshal(u); err != nil || string(b) != raw {
			t.Errorf("round trip = %s, %v\nwant %s", b, err, raw)
		}
	}
	// session_info_update keeps its own title.
	var u acp.SessionUpdate
	if err := json.Unmarshal([]byte(`{"sessionUpdate":"session_info_update","title":"T"}`), &u); err != nil || u.Title != "T" || u.ToolCall.Title != "" {
		t.Errorf("session_info_update = %+v, %v", u, err)
	}
}

// Regression (#190 review): an MCP server with "type":"stdio" (v2's shape,
// valid in v1) was refused and would have been written in the remote shape.
func TestMCPServerStdioType(t *testing.T) {
	for _, raw := range []string{
		`{"type":"stdio","name":"a","command":"c","args":["-x"],"env":[{"name":"K","value":"V"}]}`,
		`{"name":"a","command":"c","args":["-x"],"env":[{"name":"K","value":"V"}]}`,
		`{"type":"http","name":"a","url":"u","headers":[]}`,
	} {
		var s acp.MCPServer
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			t.Fatal(err)
		}
		if err := s.Validate(); err != nil {
			t.Errorf("%s: Validate: %v", raw, err)
		}
		if b, err := json.Marshal(s); err != nil || string(b) != raw {
			t.Errorf("round trip = %s, %v\nwant %s", b, err, raw)
		}
	}
	for _, bad := range []acp.MCPServer{
		{Type: "stdio", Name: "a"},
		{Type: "ws", Name: "a", URL: "u"},
		{Type: "sse", Name: "a"},
	} {
		if bad.Validate() == nil {
			t.Errorf("%+v validated", bad)
		}
	}

	c := pipe(t, acptest.NewEchoServer(t.TempDir()), &client{}, acp.ConnOptions{})
	cx := ctx(t)
	if _, err := c.Initialize(cx, acp.InitializeRequest{}); err != nil {
		t.Fatal(err)
	}
	stdio := acp.MCPServer{Type: acp.MCPStdio, Name: "notes", Command: "notes-mcp"}
	sess, err := c.NewSession(cx, acp.NewSessionRequest{Cwd: t.TempDir(), MCPServers: []acp.MCPServer{stdio}})
	if err != nil {
		t.Fatalf("session/new with a typed stdio server: %v", err)
	}
	if _, err := c.LoadSession(cx, acp.LoadSessionRequest{SessionID: sess.SessionID, Cwd: t.TempDir(), MCPServers: []acp.MCPServer{stdio}}); err != nil {
		t.Errorf("session/load with a typed stdio server: %v", err)
	}
}

// replayFrom is v2's. On a v1 connection an agent replays on resume only when
// it advertises MetaResumeReplay; otherwise replayFrom is ignored, as v1 says a
// resume MUST NOT replay.
func TestResumeReplayGatedOnV1(t *testing.T) {
	store := t.TempDir()
	h := &client{allow: true}
	var mu sync.Mutex
	var in []string
	c := pipe(t, acp.NewServer(&acptest.EchoAgent{Dir: store}, acp.ServerOptions{}), h, acp.ConnOptions{Observe: func(dir acp.Direction, frame []byte) {
		if dir == acp.Inbound {
			mu.Lock()
			in = append(in, string(frame))
			mu.Unlock()
		}
	}})
	cx := ctx(t)
	init, err := c.Initialize(cx, acp.InitializeRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if init.AgentCapabilities.SessionCapabilities.Resume == nil || init.AgentCapabilities.ReplayOnResume(init.ProtocolVersion) || c.ReplayOnResume() {
		t.Fatalf("a v1 agent without ResumeReplay advertises replay: %+v", init.AgentCapabilities.SessionCapabilities)
	}
	if !init.AgentCapabilities.ReplayOnResume(acp.ProtocolV2) {
		t.Error("v2 resume does not imply replay")
	}
	cwd := t.TempDir()
	sess, err := c.NewSession(cx, acp.NewSessionRequest{Cwd: cwd})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Prompt(cx, acp.PromptRequest{SessionID: sess.SessionID, Prompt: []acp.ContentBlock{acp.TextBlock("hi")}}); err != nil {
		t.Fatal(err)
	}
	h.take()
	if _, err := c.ResumeSession(cx, acp.ResumeSessionRequest{SessionID: sess.SessionID, Cwd: cwd, ReplayFrom: &acp.ReplayFrom{Type: acp.ReplayFromStart}}); !errors.Is(err, acp.ErrReplayUnsupported) {
		t.Errorf("client resume with replayFrom against a v1 agent: %v", err)
	}
	// Sent anyway (bypassing the client's check), replayFrom is ignored.
	mu.Lock()
	in = nil
	mu.Unlock()
	req := acp.ResumeSessionRequest{SessionID: sess.SessionID, Cwd: cwd, ReplayFrom: &acp.ReplayFrom{Type: acp.ReplayFromStart}}
	if err := c.Conn().Call(cx, acp.MethodSessionResume, req, nil); err != nil {
		t.Fatalf("session/resume: %v", err)
	}
	mu.Lock()
	if len(in) != 1 || strings.Contains(in[0], "session/update") {
		t.Errorf("v1 resume with replayFrom sent %q, want only the response", in)
	}
	mu.Unlock()
	// An unserved cursor is not refused either: the field is not looked at.
	other := acp.ReplayFrom{Raw: json.RawMessage(`{"type":"cursor","cursorId":"c1"}`), Type: "cursor"}
	req.ReplayFrom = &other
	if err := c.Conn().Call(cx, acp.MethodSessionResume, req, nil); err != nil {
		t.Errorf("v1 resume with an unknown replayFrom: %v", err)
	}
}

// The echo server advertises replay; the capability lists its cursors.
func TestResumeReplayAdvertised(t *testing.T) {
	caps := acptest.NewEchoServer(t.TempDir()).Capabilities()
	var r acp.ResumeReplay
	if ok, err := caps.SessionCapabilities.Resume.Meta.Get(acp.MetaResumeReplay, &r); !ok || err != nil || len(r.Cursors) != 1 || r.Cursors[0] != acp.ReplayFromStart {
		t.Errorf("resume._meta[%s] = %+v (%v, %v)", acp.MetaResumeReplay, r, ok, err)
	}
	if !caps.ReplayOnResume(acp.ProtocolV1) {
		t.Error("ReplayOnResume(v1) = false")
	}
}

// Prompts sent while a turn runs are held and run one at a time, in wire
// order; session/close answers the ones still held with -32002.
// promptConn opens a session on EchoServer and returns the client, the
// handler, the session id and a function that sends one prompt without
// waiting for its answer.
func promptConn(t *testing.T) (*acp.ClientConn, *client, string, func(string) *acp.Pending) {
	t.Helper()
	h := &client{}
	c := pipe(t, acptest.NewEchoServer(t.TempDir()), h, acp.ConnOptions{})
	cx := ctx(t)
	if _, err := c.Initialize(cx, acp.InitializeRequest{}); err != nil {
		t.Fatal(err)
	}
	sess, err := c.NewSession(cx, acp.NewSessionRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	prompt := func(text string) *acp.Pending {
		p, err := c.Conn().Send(acp.MethodSessionPrompt, acp.PromptRequest{SessionID: sess.SessionID, Prompt: []acp.ContentBlock{acp.TextBlock(text)}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	return c, h, sess.SessionID, prompt
}

// echoed is the text of the echo turns in ns, in order.
func echoed(ns []acp.SessionNotification) string {
	var order []string
	for _, n := range ns {
		if n.Update.Kind == acp.UpdateAgentMessageChunk && n.Update.Content.Text != "echo: " {
			order = append(order, n.Update.Content.Text)
		}
	}
	return strings.Join(order, "")
}

// waitTurn waits until the running turn has sent an update.
func waitTurn(h *client) {
	for len(h.take()) == 0 {
		time.Sleep(time.Millisecond)
	}
}

func TestHeldPromptsRunInWireOrder(t *testing.T) {
	_, h, _, prompt := promptConn(t)
	cx := ctx(t)
	var sent []*acp.Pending
	for _, text := range []string{"a", "b", "c", "d", "e"} {
		sent = append(sent, prompt(text))
	}
	var resp acp.PromptResponse
	for _, p := range sent {
		if err := p.Wait(cx, &resp); err != nil || resp.StopReason != acp.StopEndTurn {
			t.Fatalf("held prompt = %+v, %v", resp, err)
		}
	}
	if got := echoed(h.take()); got != "abcde" {
		t.Errorf("held prompts ran in order %q, want abcde", got)
	}
}

// A session/cancel covers the running turn and every prompt held behind it:
// the turn answers "cancelled", the held prompts -32800 without running.
func TestCancelDropsHeldPrompts(t *testing.T) {
	c, h, id, prompt := promptConn(t)
	cx := ctx(t)
	long := prompt(acptest.PromptLong)
	waitTurn(h)
	held := []*acp.Pending{prompt("b"), prompt(acptest.PromptLong), prompt("c")}
	if err := c.Cancel(cx, id); err != nil {
		t.Fatal(err)
	}
	var resp acp.PromptResponse
	if err := long.Wait(cx, &resp); err != nil || resp.StopReason != acp.StopCancelled {
		t.Fatalf("running turn = %+v, %v", resp, err)
	}
	for _, p := range held {
		wc, cancel := context.WithTimeout(cx, 5*time.Second)
		err := p.Wait(wc, &resp)
		cancel()
		if !isCode(err, acp.CodeRequestCancelled) {
			t.Errorf("held prompt after session/cancel = %+v, %v; want -32800", resp, err)
		}
	}
	// A prompt after the cancel is not covered by it, and runs.
	if err := prompt("z").Wait(cx, &resp); err != nil || resp.StopReason != acp.StopEndTurn {
		t.Fatalf("prompt after cancel = %+v, %v", resp, err)
	}
	if got := echoed(h.take()); got != "z" {
		t.Errorf("turns that ran = %q, want only z", got)
	}
}

// A session/cancel sent right after its prompt, before the prompt's turn has
// begun, still cancels it: the prompt answers "cancelled" and never ends its
// turn normally. Run with -count=200 -race.
func TestCancelRightAfterPrompt(t *testing.T) {
	for i := 0; i < 10; i++ {
		c, _, id, prompt := promptConn(t)
		cx := ctx(t)
		p := prompt(acptest.PromptLong)
		if err := c.Cancel(cx, id); err != nil {
			t.Fatal(err)
		}
		wc, cancel := context.WithTimeout(cx, 5*time.Second)
		var resp acp.PromptResponse
		err := p.Wait(wc, &resp)
		cancel()
		if err != nil || resp.StopReason != acp.StopCancelled {
			t.Fatalf("prompt cancelled right after it was sent = %+v, %v; want cancelled", resp, err)
		}
		_ = c.Close()
	}
}

// A session/cancel read right after a held prompt, with no pause between
// them, still covers it.
func TestCancelRightAfterHeldPrompt(t *testing.T) {
	c, h, id, prompt := promptConn(t)
	cx := ctx(t)
	long := prompt(acptest.PromptLong)
	waitTurn(h)
	held := prompt(acptest.PromptLong)
	if err := c.Cancel(cx, id); err != nil {
		t.Fatal(err)
	}
	var resp acp.PromptResponse
	if err := long.Wait(cx, &resp); err != nil || resp.StopReason != acp.StopCancelled {
		t.Fatalf("running turn = %+v, %v", resp, err)
	}
	wc, cancel := context.WithTimeout(cx, 5*time.Second)
	defer cancel()
	if err := held.Wait(wc, &resp); !isCode(err, acp.CodeRequestCancelled) {
		t.Errorf("held prompt received before session/cancel = %+v, %v; want -32800", resp, err)
	}
}

// session/close cancels the running turn, answers the prompts held behind it
// -32800, and a prompt after it finds the session gone.
func TestCloseDropsHeldPrompts(t *testing.T) {
	c, h, id, prompt := promptConn(t)
	cx := ctx(t)
	long := prompt(acptest.PromptLong)
	waitTurn(h)
	held := []*acp.Pending{prompt("f"), prompt(acptest.PromptLong)}
	if err := c.CloseSession(cx, id); err != nil {
		t.Fatal(err)
	}
	var resp acp.PromptResponse
	if err := long.Wait(cx, &resp); err != nil || resp.StopReason != acp.StopCancelled {
		t.Errorf("running turn at close = %+v, %v", resp, err)
	}
	for _, p := range held {
		wc, cancel := context.WithTimeout(cx, 5*time.Second)
		err := p.Wait(wc, &resp)
		cancel()
		if !isCode(err, acp.CodeRequestCancelled) {
			t.Errorf("held prompt at close = %+v, %v; want -32800", resp, err)
		}
	}
	if err := prompt("g").Wait(cx, &resp); !isCode(err, acp.CodeResourceNotFound) {
		t.Errorf("prompt after close = %+v, %v; want -32002", resp, err)
	}
	if got := echoed(h.take()); got != "" {
		t.Errorf("turns that ran = %q, want none", got)
	}
}
