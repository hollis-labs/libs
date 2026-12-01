package deliverymcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hollis-labs/libs/core/delivery"
)

func stdioDest(t *testing.T, capturePath string, env ...string) delivery.Destination {
	t.Helper()
	e, _ := json.Marshal(append([]string{"GO_WANT_HELPER_PROCESS=1"}, env...))
	return dest("inbox", fmt.Sprintf(`{"transport": "stdio", "command": %q,
		"args": ["-test.run=TestHelperProcessMCPServer", "--", %q], "env": %s, "tool": "create_inbox_item"}`, os.Args[0], capturePath, e))
}

// A stdio server inherits only the allowlisted environment, plus what the
// destination passes.
func TestExecutor_StdioEnvIsAllowlisted(t *testing.T) {
	t.Setenv("DELIVERY_TEST_SECRET", "not-for-the-server")
	t.Setenv("DELIVERY_TEST_PASSED", "passed-through")
	capturePath := filepath.Join(t.TempDir(), "call.json")
	if _, err := (Executor{}).Execute(context.Background(), stdioDest(t, capturePath, "DELIVERY_TEST_PASSED"), testPayload()); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(capturePath)
	var got map[string]any
	_ = json.Unmarshal(raw, &got)
	if got["secret"] != "" || got["passed"] != "passed-through" {
		t.Fatalf("server env: %v", got)
	}
}

// A tool result marked isError is a failed (retryable) delivery, not a receipt.
func TestExecutor_ToolErrorIsAFailure(t *testing.T) {
	capturePath := filepath.Join(t.TempDir(), "call.json")
	_, err := (Executor{}).Execute(context.Background(), stdioDest(t, capturePath, "HELPER_TOOL_ERROR=1"), testPayload())
	if err == nil || !delivery.IsRetryable(err) || !strings.Contains(err.Error(), "inbox is closed") {
		t.Fatalf("want a retryable tool error, got %v", err)
	}
}

// A malformed env entry is an error, not dropped; the message shows no value.
func TestExecutor_MalformedEnvEntry(t *testing.T) {
	_, err := (Executor{}).Execute(context.Background(), stdioDest(t, "x", "=hidden-value"), testPayload())
	if err == nil || strings.Contains(err.Error(), "hidden-value") {
		t.Fatalf("want an env error without the value, got %v", err)
	}
	if timeoutFor(0).Seconds() != 30 || timeoutFor(2).Seconds() != 2 {
		t.Fatal("timeoutFor")
	}
}
