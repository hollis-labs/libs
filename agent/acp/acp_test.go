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
	if _, err := c.Prompt(cx, acp.PromptRequest{SessionID: id, Prompt: []acp.ContentBlock{acp.TextBlock("x")}}); !isCode(err, acp.CodeResourceNotFound) {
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
	if _, err := c.Prompt(cx, acp.PromptRequest{SessionID: sess.SessionID, Prompt: []acp.ContentBlock{acp.TextBlock("x")}}); !isCode(err, acp.CodeInvalidRequest) {
		t.Errorf("second prompt during a turn: %v", err)
	}
	if err := c.Cancel(cx, sess.SessionID); err != nil {
		t.Fatal(err)
	}
	if resp := <-got; resp.StopReason != acp.StopCancelled {
		t.Errorf("cancelled turn stopReason = %q", resp.StopReason)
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
		{"http mcp", acp.MCPServer{Type: "http", Name: "a", URL: "u"}, `{"type":"http","name":"a","url":"u","headers":[]}`},
		{"text chunk", acp.AgentText("hi"), `{"content":{"type":"text","text":"hi"},"sessionUpdate":"agent_message_chunk"}`},
		{"tool call", acp.StartToolCall(acp.ToolCallUpdate{ToolCallID: "c", Status: "pending", RawInput: json.RawMessage(`{"a":1}`)}),
			`{"rawInput":{"a":1},"sessionUpdate":"tool_call","status":"pending","toolCallId":"c"}`},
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
