package acptest_test

import (
	"encoding/json"
	"testing"

	acp "github.com/hollis-labs/libs/agent/acp"
	"github.com/hollis-labs/libs/agent/acp/acptest"
	hacp "github.com/hollis-labs/libs/harness/core/adapters/acp"
)

// The harness client role (harness/core/adapters/acp) keeps its own types; it
// cannot import this module, which sits in a higher group. These tests pin the
// two sets of types to one wire shape.

func TestMCPServersAlignWithHarnessClient(t *testing.T) {
	servers := []hacp.MCPServer{
		{Name: "files", Command: "files-mcp", Args: []string{"--root", "/w"}, Env: map[string]string{"B": "2", "A": "1"}},
		{Name: "web", URL: "https://mcp.example/", Headers: map[string]string{"X-Key": "k"}},
		{Name: "bare", Command: "bare-mcp"},
	}
	wire, skipped, err := hacp.SessionMCPServers(servers, true)
	if err != nil || len(skipped) != 0 {
		t.Fatal(err, skipped)
	}
	want, _ := json.Marshal(wire)
	var ours []acp.MCPServer
	for _, s := range servers {
		ours = append(ours, acptest.FromHarnessMCPServer(s))
	}
	got, _ := json.Marshal(ours)
	if !jsonEqual(t, got, want) {
		t.Errorf("mcpServers\n ours    %s\n harness %s", got, want)
	}
	var back []acp.MCPServer
	if err := json.Unmarshal(want, &back); err != nil {
		t.Fatal(err)
	}
	for _, s := range back {
		if err := s.Validate(); err != nil {
			t.Errorf("harness server %q does not validate here: %v", s.Name, err)
		}
	}
}

func TestInitializeAlignsWithHarnessClient(t *testing.T) {
	srv := acptest.NewEchoServer(t.TempDir())
	resp := acp.InitializeResponse{ProtocolVersion: acp.ProtocolV1, AgentCapabilities: srv.Capabilities(), AuthMethods: []acp.AuthMethod{{ID: "key", Name: "Key", Type: "agent"}}}
	resp.AgentCapabilities.MCPCapabilities.HTTP = true
	raw, _ := json.Marshal(resp)
	parsed, err := hacp.ParseInitializeResult(raw, acp.ProtocolV1)
	if err != nil {
		t.Fatal(err)
	}
	if !parsed.LoadSession || !parsed.SessionClose || !parsed.MCPHTTP || len(parsed.AuthMethods) != 1 || parsed.AuthMethods[0].ID != "key" {
		t.Errorf("harness read %+v from %s", parsed, raw)
	}
}

func TestPermissionAlignsWithHarnessClient(t *testing.T) {
	req := acp.RequestPermissionRequest{
		SessionID: "s",
		ToolCall:  acp.ToolCallUpdate{ToolCallID: "c", Title: "Run", Kind: "execute", Status: acp.ToolPending, RawInput: json.RawMessage(`{"command":"ls"}`)},
		Options:   acp.DefaultPermissionOptions(),
	}
	raw, _ := json.Marshal(req)
	var theirs hacp.PermissionRequest
	if err := json.Unmarshal(raw, &theirs); err != nil {
		t.Fatal(err)
	}
	if theirs.SessionID != "s" || theirs.ToolCall.ToolCallID != "c" || string(theirs.ToolCall.RawInput) != `{"command":"ls"}` || len(theirs.Options) != 3 {
		t.Errorf("harness read %+v", theirs)
	}
	for i, o := range theirs.Options {
		if string(o.Kind) != string(req.Options[i].Kind) || o.OptionID != req.Options[i].OptionID {
			t.Errorf("option %d: %+v vs %+v", i, o, req.Options[i])
		}
	}
	// The harness client's answer decodes as ours.
	for _, res := range []hacp.PermissionResolution{{Outcome: hacp.PermissionOutcomeSelected, Option: hacp.PermissionOption{OptionID: "allow_once"}}, {Outcome: hacp.PermissionOutcomeCancelled}} {
		b, _ := json.Marshal(res.Result())
		var ours acp.RequestPermissionResponse
		if err := json.Unmarshal(b, &ours); err != nil || ours.Outcome.Outcome != string(res.Outcome) {
			t.Errorf("harness answer %s decoded as %+v, %v", b, ours, err)
		}
	}
}

func jsonEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	ab, _ := json.Marshal(x)
	bb, _ := json.Marshal(y)
	return string(ab) == string(bb)
}
