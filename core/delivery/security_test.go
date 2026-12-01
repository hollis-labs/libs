package delivery

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The cli command inherits only the allowlisted environment: a credential the
// delivering process holds does not reach it unless the destination passes it.
func TestCLIExecutor_EnvIsAllowlisted(t *testing.T) {
	t.Setenv("DELIVERY_TEST_SECRET", "not-for-the-child")
	t.Setenv("DELIVERY_TEST_PASSED", "passed-through")
	capturePath := filepath.Join(t.TempDir(), "cli-payload.json")
	destination := dest("cli-env", KindCLI, fmt.Sprintf(`{
		"command": %q,
		"args": ["-test.run=TestHelperProcessCLIDestination", "--", %q],
		"env": ["GO_WANT_HELPER_PROCESS=1", "DELIVERY_TEST_PASSED"]
	}`, os.Args[0], capturePath))
	if _, err := (CLIExecutor{}).Execute(context.Background(), destination, testPayload()); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(capturePath)
	var got map[string]string
	_ = json.Unmarshal(raw, &got)
	if got["secret"] != "" || got["passed"] != "passed-through" {
		t.Fatalf("child env: secret=%q passed=%q", got["secret"], got["passed"])
	}
	bad := dest("cli-env", KindCLI, fmt.Sprintf(`{"command": %q, "env": ["=x"]}`, os.Args[0]))
	if _, err := (CLIExecutor{}).Execute(context.Background(), bad, testPayload()); err == nil || strings.Contains(err.Error(), "x\"") {
		t.Fatalf("a malformed env entry: %v", err)
	}
}

// A small timeout_seconds is honoured (it used to be raised to 30s).
func TestCLIExecutor_TimeoutIsHonoured(t *testing.T) {
	capturePath := filepath.Join(t.TempDir(), "cli-payload.json")
	destination := dest("cli-slow", KindCLI, fmt.Sprintf(`{
		"command": %q, "timeout_seconds": 1,
		"args": ["-test.run=TestHelperProcessCLIDestination", "--", %q],
		"env": ["GO_WANT_HELPER_PROCESS=1", "HELPER_SLEEP=5s"]
	}`, os.Args[0], capturePath))
	start := time.Now()
	_, err := (CLIExecutor{}).Execute(context.Background(), destination, testPayload())
	if err == nil || !IsRetryable(err) || !strings.Contains(err.Error(), "timed out") || time.Since(start) > 4*time.Second {
		t.Fatalf("want a timeout after about 1s, got %v after %s", err, time.Since(start))
	}
	if callTimeout(0) != 30*time.Second || callTimeout(-1) != 30*time.Second || callTimeout(2) != 2*time.Second {
		t.Fatal("callTimeout defaults")
	}
}

// Values expanded from the environment never reach the receipt reference,
// errors or probe messages.
func TestAPIExecutor_RedactsExpandedURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer srv.Close()
	t.Setenv("DELIVERY_TEST_HOOK", srv.URL+"/hooks/tok-path-secret")
	t.Setenv("DELIVERY_TEST_TOKEN", "tok-query-secret")
	d := dest("api", KindAPI, `{"base_url": "${DELIVERY_TEST_HOOK}", "path": "/send?token=${DELIVERY_TEST_TOKEN}&x=1", "health_path": "/send?token=${DELIVERY_TEST_TOKEN}"}`)
	ref, err := (APIExecutor{}).Execute(context.Background(), d, testPayload())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ref, "secret") || !strings.Contains(ref, "${DELIVERY_TEST_HOOK}") {
		t.Fatalf("ref %q", ref)
	}
	p, err := (APIExecutor{}).Probe(context.Background(), d)
	if err != nil || strings.Contains(p.Message, "secret") {
		t.Fatalf("probe %+v %v", p, err)
	}

	// A literal URL (no $VAR) is shown, but never its user info or query values.
	withUser := (&url.URL{Scheme: "http", User: url.UserPassword("user", "pw-secret"), Host: "127.0.0.1:1"}).String()
	lit := dest("api", KindAPI, fmt.Sprintf(`{"base_url": %q, "path": "/x?key=lit-secret", "timeout_seconds": 2}`, withUser))
	_, err = (APIExecutor{}).Execute(context.Background(), lit, testPayload())
	if err == nil || !IsRetryable(err) || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "127.0.0.1:1/x?key=REDACTED") {
		t.Fatalf("transport error %v", err)
	}
}

// A symlink under the root cannot lead a write outside it, and an existing
// symlink is never written through.
func TestFileExecutor_SymlinksCannotEscapeRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "out")
	outside := t.TempDir()
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	payload := testPayload()
	payload.Metadata["p"] = "link/x"
	_, err := (FileExecutor{}).Execute(context.Background(), dest("d", KindFile, fmt.Sprintf(`{"root":%q,"path_template":"{path:p}"}`, root)), payload)
	if err == nil || !strings.Contains(err.Error(), "escapes root") {
		t.Fatalf("want an escape error, got %v", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("wrote outside the root: %v", entries)
	}

	target := filepath.Join(root, "item-123")
	if err := os.MkdirAll(target, 0o750); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(outside, "victim")
	if err := os.Symlink(victim, filepath.Join(target, "payload.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := (FileExecutor{}).Execute(context.Background(), dest("d", KindFile, fmt.Sprintf(`{"root":%q}`, root)), testPayload()); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("want a symlink refusal, got %v", err)
	}
	if _, err := os.Stat(victim); err == nil {
		t.Fatal("wrote through a symlink")
	}
}

// Retries back off exponentially, capped.
func TestBackoffDoubles(t *testing.T) {
	p := RetryPolicy{MaxAttempts: 10, BackoffMS: 100}
	for attempt, want := range map[int]time.Duration{1: 100 * time.Millisecond, 2: 200 * time.Millisecond, 3: 400 * time.Millisecond, 20: MaxBackoff} {
		if got := Backoff(p, attempt); got != want {
			t.Fatalf("attempt %d: %s, want %s", attempt, got, want)
		}
	}
	if Backoff(RetryPolicy{}, 3) != 0 {
		t.Fatal("no backoff configured")
	}
}
