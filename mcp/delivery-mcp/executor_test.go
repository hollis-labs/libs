package deliverymcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hollis-labs/libs/core/delivery"
	gomcpserver "github.com/hollis-labs/libs/mcp/plugin-mcp/go-mcp/server"
	httptransport "github.com/hollis-labs/libs/mcp/plugin-mcp/go-mcp/transport/http"
)

func testPayload() delivery.Payload {
	return delivery.Payload{
		Subject:   delivery.Subject{ID: "item-123", Revision: "3"},
		MediaType: "text/markdown",
		Body:      []byte("# Session: roadmap-review\n\nThe roadmap starts with deterministic ingest and search.\n"),
		Metadata: map[string]string{
			"title":       "Session: roadmap-review",
			"source_type": "session",
		},
	}
}

func dest(name, config string) delivery.Destination {
	return delivery.Destination{Name: name, Kind: Kind, Config: json.RawMessage(config)}
}

type captured struct {
	mu        sync.Mutex
	name      string
	arguments map[string]any
}

func (c *captured) get() (string, map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.name, c.arguments
}

func fakeHTTPServer(t *testing.T, tool, reply string) (*httptest.Server, *captured) {
	t.Helper()
	got := &captured{}
	srv := gomcpserver.NewServer("fake-peer", "0.0.1")
	srv.RegisterTool(gomcpserver.Tool{
		Name:        tool,
		Description: "fake",
		InputSchema: gomcpserver.EmptyObjectSchema(),
		Handler: func(_ context.Context, args map[string]any) (any, error) {
			got.mu.Lock()
			got.name, got.arguments = tool, args
			got.mu.Unlock()
			return reply, nil
		},
	})
	httpSrv := httptest.NewServer(httptransport.NewHandler(srv, httptransport.HandlerOptions{}))
	t.Cleanup(httpSrv.Close)
	return httpSrv, got
}

// A fixed argument shape for one tool is an arguments template in
// destination config. Runs over stdio against a helper process.
func TestExecutor_StdioInboxArgumentsAsTemplate(t *testing.T) {
	capturePath := filepath.Join(t.TempDir(), "tool-call.json")
	destination := dest("inbox", fmt.Sprintf(`{
		"transport": "stdio",
		"command": %q,
		"args": ["-test.run=TestHelperProcessMCPServer", "--", %q],
		"env": ["GO_WANT_HELPER_PROCESS=1"],
		"tool": "create_inbox_item",
		"arguments": {
			"title": "[P] {{.Metadata.title}}",
			"notes_md": "{{.Body}}",
			"type": "note",
			"tags": ["item", "pipeline"],
			"contexts": ["@inbox"]
		}
	}`, os.Args[0], capturePath))

	ref, err := Executor{}.Execute(context.Background(), destination, testPayload())
	if err != nil {
		t.Fatalf("execute mcp destination: %v", err)
	}
	if ref != "mcp:create_inbox_item:ok" {
		t.Fatalf("unexpected ref: %s", ref)
	}
	raw, err := os.ReadFile(capturePath)
	if err != nil {
		t.Fatalf("read capture file: %v", err)
	}
	var got struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode capture file: %v", err)
	}
	if got.Name != "create_inbox_item" {
		t.Fatalf("unexpected tool name: %s", got.Name)
	}
	if got.Arguments["type"] != "note" || got.Arguments["title"] != "[P] Session: roadmap-review" {
		t.Fatalf("unexpected arguments: %#v", got.Arguments)
	}
	if notes, _ := got.Arguments["notes_md"].(string); !strings.Contains(notes, "deterministic ingest and search") {
		t.Fatalf("expected payload body in notes: %s", notes)
	}
	if tags, _ := got.Arguments["tags"].([]any); len(tags) != 2 {
		t.Fatalf("expected tags passed through, got %#v", got.Arguments["tags"])
	}
}

// A review-queue request (kind, idempotency key, length limits, source) is
// an arguments template.
func TestExecutor_HTTPReviewQueueArgumentsAsTemplate(t *testing.T) {
	srv, got := fakeHTTPServer(t, "review.enqueue", `{"item_id":"interaction_fake"}`)
	destination := dest("review-queue", fmt.Sprintf(`{
		"transport": "http",
		"base_url": %q,
		"tool": "review.enqueue",
		"arguments": {
			"contract_version": "1.0",
			"kind": "attention",
			"idempotency_key": "pipeline:{{.Subject.ID}}",
			"title": "{{.Metadata.title | truncate 160}}",
			"summary": "A pipeline item was routed for your review.",
			"source": {"application_id": "pipeline", "agent_id": "router"},
			"details_markdown": "{{.Body | truncate 65536}}"
		}
	}`, srv.URL))

	ref, err := Executor{}.Execute(context.Background(), destination, testPayload())
	if err != nil {
		t.Fatalf("execute mcp http destination: %v", err)
	}
	if !strings.HasPrefix(ref, "mcp:review.enqueue:") || !strings.Contains(ref, "interaction_fake") {
		t.Fatalf("unexpected ref: %s", ref)
	}
	name, args := got.get()
	if name != "review.enqueue" || args["kind"] != "attention" {
		t.Fatalf("unexpected call %s %#v", name, args)
	}
	if args["idempotency_key"] != "pipeline:item-123" {
		t.Fatalf("expected idempotency key derived from subject id, got %#v", args["idempotency_key"])
	}
	if args["title"] != "Session: roadmap-review" {
		t.Fatalf("unexpected title: %#v", args["title"])
	}
	source, _ := args["source"].(map[string]any)
	if source["application_id"] != "pipeline" || source["agent_id"] != "router" {
		t.Fatalf("unexpected source: %#v", source)
	}
	if details, _ := args["details_markdown"].(string); !strings.Contains(details, "deterministic ingest and search") {
		t.Fatalf("expected payload body in details_markdown: %s", details)
	}
}

// A new MCP integration is destination config only.
func TestExecutor_HTTPTemplatedArguments(t *testing.T) {
	srv, got := fakeHTTPServer(t, "notes.capture", `{"ok":true}`)
	destination := dest("notes-capture", fmt.Sprintf(`{
		"transport": "http",
		"base_url": %q,
		"tool": "notes.capture",
		"arguments": {
			"title": "{{.Metadata.title | truncate 10}}",
			"body": "{{.Body}}",
			"source": {"application_id": "pipeline", "item_id": "{{.Subject.ID}}"},
			"tags": ["routed", "{{.Metadata.source_type}}"]
		}
	}`, srv.URL))

	payload := testPayload()
	ref, err := Executor{}.Execute(context.Background(), destination, payload)
	if err != nil {
		t.Fatalf("execute mcp http destination: %v", err)
	}
	if !strings.HasPrefix(ref, "mcp:notes.capture:") {
		t.Fatalf("unexpected ref: %s", ref)
	}
	_, args := got.get()
	if args["title"] != "Session: r" {
		t.Fatalf("expected truncated title, got %#v", args["title"])
	}
	if args["body"] != string(payload.Body) {
		t.Fatalf("expected body to be the payload body, got %q", args["body"])
	}
	if source, _ := args["source"].(map[string]any); source["item_id"] != "item-123" {
		t.Fatalf("expected nested map field rendered, got %#v", args["source"])
	}
	if tags, _ := args["tags"].([]any); len(tags) != 2 || tags[1] != "session" {
		t.Fatalf("expected slice element rendered, got %#v", args["tags"])
	}
}

func TestExecutor_HTTPMissingBaseURL(t *testing.T) {
	_, err := Executor{}.Execute(context.Background(), dest("review-queue", `{"transport":"http","tool":"x"}`), testPayload())
	if err == nil || !strings.Contains(err.Error(), "missing base_url") {
		t.Fatalf("expected missing base_url error, got %v", err)
	}
}

func TestExecutor_ConfigErrors(t *testing.T) {
	for cfg, want := range map[string]string{
		`{"transport":"stdio"}`:                                "missing command",
		`{"transport":"carrier-pigeon","tool":"x"}`:            "unsupported mcp transport",
		`{"transport":"http","base_url":"http://127.0.0.1:1"}`: "missing tool",
	} {
		_, err := Executor{}.Execute(context.Background(), dest("d", cfg), testPayload())
		if err == nil || !strings.Contains(err.Error(), want) || delivery.IsRetryable(err) {
			t.Fatalf("%s: expected non-retryable %q, got %v", cfg, want, err)
		}
	}
}

func TestExecutor_UnreachableIsRetryableThroughRegistry(t *testing.T) {
	reg := delivery.NewDefaultRegistry("")
	if err := reg.Register(Kind, Executor{}); err != nil {
		t.Fatal(err)
	}
	receipt, err := reg.Deliver(context.Background(), dest("down", `{"transport":"http","base_url":"http://127.0.0.1:1/mcp","tool":"x","retry":{"max_attempts":2,"backoff_ms":1}}`), testPayload())
	if err == nil || !delivery.IsRetryable(err) || receipt.Attempts != 2 {
		t.Fatalf("expected two retryable attempts, got %+v %v", receipt, err)
	}
}

func TestExecutor_ReceiptThroughRegistry(t *testing.T) {
	srv, _ := fakeHTTPServer(t, "notes.capture", "done")
	reg := delivery.NewRegistry()
	_ = reg.Register(Kind, Executor{})
	receipt, err := reg.Deliver(context.Background(), dest("notes", fmt.Sprintf(`{"transport":"http","base_url":%q,"tool":"notes.capture"}`, srv.URL)), testPayload())
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Subject.ID != "item-123" || receipt.Subject.Revision != "3" || receipt.Kind != Kind || receipt.Ref != "mcp:notes.capture:done" || receipt.Attempts != 1 {
		t.Fatalf("unexpected receipt %+v", receipt)
	}
}

// The probe honours the http transport instead of assuming stdio.
func TestProbe_HTTPTransport(t *testing.T) {
	srv, _ := fakeHTTPServer(t, "review.enqueue", "{}")
	result, err := Executor{}.Probe(context.Background(), dest("review-queue", fmt.Sprintf(`{"transport":"http","base_url":%q}`, srv.URL)))
	if err != nil {
		t.Fatalf("probe mcp http destination: %v", err)
	}
	if !result.Reachable || !strings.Contains(result.Message, srv.URL) {
		t.Fatalf("unexpected probe result: %+v", result)
	}
}

func TestProbe_Stdio(t *testing.T) {
	result, err := Executor{}.Probe(context.Background(), dest("inbox", fmt.Sprintf(`{"command":%q,"args":["-test.run=TestHelperProcessMCPServer","--",%q],"env":["GO_WANT_HELPER_PROCESS=1"]}`,
		os.Args[0], filepath.Join(t.TempDir(), "unused.json"))))
	if err != nil {
		t.Fatalf("probe stdio: %v", err)
	}
	if !result.Reachable || !strings.HasPrefix(result.Message, "mcp_ready:") {
		t.Fatalf("unexpected probe result: %+v", result)
	}
	result, err = Executor{}.Probe(context.Background(), dest("inbox", `{"command":"definitely-not-a-command-delivery-test"}`))
	if err != nil || result.Reachable || !strings.HasPrefix(result.Message, "command_not_found:") {
		t.Fatalf("expected command_not_found, got %+v %v", result, err)
	}
	result, err = Executor{}.Probe(context.Background(), dest("down", `{"transport":"http","base_url":"http://127.0.0.1:1/mcp"}`))
	if err != nil || result.Reachable || !strings.HasPrefix(result.Message, "connect_failed:") {
		t.Fatalf("expected connect_failed, got %+v %v", result, err)
	}
}

// TestHelperProcessMCPServer is re-executed as a stdio MCP server. It speaks
// the initialize handshake and tools/call, writing each call to the capture
// path after "--".
func TestHelperProcessMCPServer(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	capturePath := ""
	for i, arg := range os.Args {
		if arg == "--" && i+1 < len(os.Args) {
			capturePath = os.Args[i+1]
			break
		}
	}
	if capturePath == "" {
		os.Exit(2)
	}

	type request struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id,omitempty"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
	}
	type rpcError struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	type response struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id,omitempty"`
		Result  any             `json:"result,omitempty"`
		Error   *rpcError       `json:"error,omitempty"`
	}

	reader := bufio.NewReader(os.Stdin)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			os.Exit(0)
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var req request
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		if len(req.ID) == 0 {
			continue // notifications get no response
		}

		rsp := response{JSONRPC: "2.0", ID: req.ID}
		switch req.Method {
		case "initialize":
			// Echo back the client's protocolVersion so this fixture never
			// needs to track the SDK's supported set.
			var params struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(req.Params, &params)
			rsp.Result = map[string]any{
				"protocolVersion": params.ProtocolVersion,
				"serverInfo":      map[string]any{"name": "delivery-test-mcp", "version": "1.0.0"},
				"capabilities":    map[string]any{"tools": map[string]any{}},
			}
		case "ping":
			rsp.Result = map[string]any{}
		case "tools/call":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			if err := json.Unmarshal(req.Params, &params); err == nil {
				raw, _ := json.Marshal(map[string]any{"name": params.Name, "arguments": params.Arguments,
					"secret": os.Getenv("DELIVERY_TEST_SECRET"), "passed": os.Getenv("DELIVERY_TEST_PASSED")})
				_ = os.WriteFile(capturePath, raw, 0o600)
			}
			rsp.Result = map[string]any{"content": []map[string]any{{"type": "text", "text": "ok"}}}
			if os.Getenv("HELPER_TOOL_ERROR") == "1" {
				rsp.Result = map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": "inbox is closed"}}}
			}
		default:
			// Refusing unknown methods (for example server/discover) makes the
			// client fall back to the initialize handshake.
			rsp.Error = &rpcError{Code: -32601, Message: "method not found: " + req.Method}
		}
		out, _ := json.Marshal(rsp)
		fmt.Fprintf(os.Stdout, "%s\n", out)
	}
}
