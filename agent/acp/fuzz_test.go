package acp_test

import (
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	acp "github.com/hollis-labs/libs/agent/acp"
	"github.com/hollis-labs/libs/agent/acp/acptest"
)

var seeds = []string{
	`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{"fs":{"readTextFile":false,"writeTextFile":false},"terminal":false}}}`,
	`{"jsonrpc":"2.0","id":"a","method":"session/new","params":{"cwd":"/w","mcpServers":[{"name":"n","command":"c","args":[],"env":[]}]}}`,
	`{"jsonrpc":"2.0","id":null,"method":"session/prompt","params":{"sessionId":"s","prompt":[{"type":"text","text":"hi"}]}}`,
	`{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"s"}}`,
	`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"tool_call","toolCallId":"c","content":[{"type":"diff","path":"/a"}]}}}`,
	`{"jsonrpc":"2.0","id":3,"method":"session/resume","params":{"sessionId":"s","cwd":"/w","replayFrom":{"type":"start"}}}`,
	`{"jsonrpc":"2.0","id":4,"method":"session/request_permission","params":{"sessionId":"s","toolCall":{"toolCallId":"c"},"options":[]}}`,
	`{"jsonrpc":"2.0","id":5,"result":{"stopReason":"end_turn"}}`,
	`{"jsonrpc":"2.0","id":6,"error":{"code":-32800,"message":"cancelled","data":{"x":1}}}`,
	`{"jsonrpc":"2.0","id":7,"method":"_example.acptest/ping","params":[1]}`,
	`{"jsonrpc":"2.0","id":{},"method":"x"}`,
	`[{"jsonrpc":"2.0"}]`,
	`{"jsonrpc":"2.0"}`,
	``,
}

// FuzzDecodeFrame checks that decoding an inbound frame never panics and that
// every frame it accepts is classified consistently with its fields, and that
// the typed params of every ACP method decode without panicking.
func FuzzDecodeFrame(f *testing.F) {
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		fr, err := acp.DecodeFrame(data)
		if err != nil {
			return
		}
		switch fr.Kind {
		case acp.FrameRequest:
			if fr.Method == "" || fr.ID.IsZero() {
				t.Fatalf("request without method or id: %+v", fr)
			}
		case acp.FrameNotification:
			if fr.Method == "" || !fr.ID.IsZero() {
				t.Fatalf("notification without method or with id: %+v", fr)
			}
		case acp.FrameResponse:
			if fr.ID.IsZero() || (fr.Result == nil) == (fr.Error == nil) {
				t.Fatalf("bad response: %+v", fr)
			}
		default:
			t.Fatalf("unclassified frame %+v", fr)
		}
		if !fr.ID.IsZero() && !json.Valid([]byte(fr.ID.String())) {
			t.Fatalf("id %q is not JSON", fr.ID)
		}
		for _, v := range []any{
			&acp.InitializeRequest{}, &acp.NewSessionRequest{}, &acp.LoadSessionRequest{}, &acp.ResumeSessionRequest{},
			&acp.PromptRequest{}, &acp.SessionNotification{}, &acp.RequestPermissionRequest{}, &acp.SetConfigOptionRequest{},
			&acp.ListSessionsRequest{}, &acp.PromptResponse{}, &acp.RequestPermissionResponse{},
		} {
			_ = json.Unmarshal(fr.Params, v)
			_ = json.Unmarshal(fr.Result, v)
		}
	})
}

// FuzzServeFrame feeds an initialized agent connection one arbitrary inbound
// frame and checks that it neither panics nor stops serving: an initialize
// sent afterwards is still answered.
func FuzzServeFrame(f *testing.F) {
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	dir := f.TempDir()
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, b := range data {
			if b == '\n' || b == '\r' {
				return // one frame per line; a newline would make it several
			}
		}
		ar, cw := io.Pipe()
		cr, aw := io.Pipe()
		srv := acptest.NewEchoServer(dir)
		done := make(chan error, 1)
		go func() { done <- srv.Serve(context.Background(), acp.NewStdioTransport(ar, aw)) }()
		client := acp.NewStdioTransport(cr, cw)
		go func() {
			_ = client.WriteFrame([]byte(seeds[0]))
			if len(data) > 0 {
				_ = client.WriteFrame(data)
			}
			_ = client.WriteFrame([]byte(`{"jsonrpc":"2.0","id":"probe","method":"initialize","params":{"protocolVersion":1}}`))
		}()
		deadline := time.AfterFunc(10*time.Second, func() { _ = client.Close() })
		defer deadline.Stop()
		for {
			frame, err := client.ReadFrame()
			if err != nil {
				t.Fatalf("connection ended before the probe was answered: %v", err)
			}
			fr, err := acp.DecodeFrame(frame)
			if err != nil {
				t.Fatalf("server wrote an invalid frame %q: %v", frame, err)
			}
			if fr.Kind == acp.FrameResponse && fr.ID.String() == `"probe"` {
				break
			}
		}
		_ = client.Close()
		<-done
	})
}
