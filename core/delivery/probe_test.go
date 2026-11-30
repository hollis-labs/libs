package delivery

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProbe_File(t *testing.T) {
	root := filepath.Join(t.TempDir(), "corpus")
	result, err := Probe(context.Background(), dest("local-corpus", KindFile, fmt.Sprintf(`{"root":%q}`, root)))
	if err != nil {
		t.Fatalf("probe file destination: %v", err)
	}
	if !result.Reachable || !strings.Contains(result.Message, "filesystem_ready:") {
		t.Fatalf("unexpected probe result: %+v", result)
	}
	result, err = Probe(context.Background(), dest("x", KindFile, fmt.Sprintf(`{"root":%q}`, filepath.Join(root, "missing", "deeper"))))
	if err != nil || result.Reachable || !strings.HasPrefix(result.Message, "parent_missing:") {
		t.Fatalf("expected parent_missing, got %+v %v", result, err)
	}
}

// The health check path is destination config.
func TestProbe_APIHealthPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	result, err := Probe(context.Background(), dest("mailbox", KindAPI, fmt.Sprintf(`{"base_url":%q,"health_path":"/api/health"}`, srv.URL)))
	if err != nil {
		t.Fatalf("probe api destination: %v", err)
	}
	if !result.Reachable || !strings.Contains(result.Message, "/api/health") {
		t.Fatalf("unexpected probe result: %+v", result)
	}

	result, err = Probe(context.Background(), dest("mailbox", KindAPI, fmt.Sprintf(`{"base_url":%q}`, srv.URL)))
	if err != nil || !result.Reachable || !strings.HasPrefix(result.Message, "tcp_ready:") {
		t.Fatalf("expected tcp_ready without health_path, got %+v %v", result, err)
	}

	result, err = Probe(context.Background(), dest("mailbox", KindAPI, fmt.Sprintf(`{"base_url":%q,"health_path":"/nope"}`, srv.URL)))
	if err != nil || result.Reachable || result.Message != "health_status:404" {
		t.Fatalf("expected health_status:404, got %+v %v", result, err)
	}
}

func TestProbe_Callback(t *testing.T) {
	result, err := Probe(context.Background(), dest("wake", KindCallback, `{"target":"https://wake.example.com/agent/wake","generator":"wiki_page"}`))
	if err != nil {
		t.Fatalf("probe callback destination: %v", err)
	}
	if !result.Reachable || !strings.Contains(result.Message, "config_valid:") {
		t.Fatalf("unexpected probe result: %+v", result)
	}
}

func TestProbe_Callback_MissingTarget(t *testing.T) {
	_, err := Probe(context.Background(), dest("wake", KindCallback, `{"generator":"wiki_page"}`))
	if err == nil || !strings.Contains(err.Error(), "missing target") {
		t.Fatalf("expected missing target error, got %v", err)
	}
}

func TestProbe_Callback_MalformedTarget(t *testing.T) {
	result, err := Probe(context.Background(), dest("wake", KindCallback, `{"target":"not-a-url","generator":"wiki_page"}`))
	if err != nil {
		t.Fatalf("probe callback destination: %v", err)
	}
	if result.Reachable || !strings.Contains(result.Message, "invalid_target:") {
		t.Fatalf("expected malformed target to be reported as invalid: %+v", result)
	}
}

func TestProbe_Callback_MissingGenerator(t *testing.T) {
	result, err := Probe(context.Background(), dest("wake", KindCallback, `{"target":"https://wake.example.com/agent/wake"}`))
	if err != nil {
		t.Fatalf("probe callback destination: %v", err)
	}
	if result.Reachable || !strings.Contains(result.Message, "missing_generator") {
		t.Fatalf("expected missing generator to be reported as invalid: %+v", result)
	}
}

// An unreachable target still validates, because the probe never does network I/O.
func TestProbe_Callback_NeverDialsOut(t *testing.T) {
	result, err := Probe(context.Background(), dest("wake-unreachable", KindCallback, `{"target":"https://127.0.0.1:1/agent/wake","generator":"wiki_page"}`))
	if err != nil {
		t.Fatalf("probe callback destination: %v", err)
	}
	if !result.Reachable {
		t.Fatalf("expected config-only validation to succeed regardless of reachability: %+v", result)
	}
}

func TestProbe_CLI(t *testing.T) {
	result, err := Probe(context.Background(), dest("cli-export", KindCLI, fmt.Sprintf(`{"command":%q,"args":["-test.run=TestHelperProcessCLIDestination","--",%q],"env":["GO_WANT_HELPER_PROCESS=1"]}`,
		os.Args[0], filepath.Join(t.TempDir(), "capture.json"))))
	if err != nil {
		t.Fatalf("probe cli destination: %v", err)
	}
	if !result.Reachable || !strings.Contains(result.Message, "cli_ready:") {
		t.Fatalf("unexpected probe result: %+v", result)
	}
	result, err = Probe(context.Background(), dest("cli-export", KindCLI, `{"command":"definitely-not-a-command-delivery-test"}`))
	if err != nil || result.Reachable || !strings.HasPrefix(result.Message, "command_not_found:") {
		t.Fatalf("expected command_not_found, got %+v %v", result, err)
	}
}

func TestProbe_File_AnchorsRelativeRootToBaseDir(t *testing.T) {
	baseDir := t.TempDir()
	chdir(t, t.TempDir())

	result, err := NewDefaultRegistry(baseDir).Probe(context.Background(), dest("local-corpus", KindFile, `{"root":"./corpus"}`))
	if err != nil {
		t.Fatalf("probe file destination: %v", err)
	}
	want := "filesystem_ready:" + filepath.Join(baseDir, "corpus")
	if !result.Reachable || result.Message != want {
		t.Fatalf("relative root not anchored to base dir: got %+v, want %s", result, want)
	}
}

func TestProbe_CLI_AnchorsRelativeWorkingDirToBaseDir(t *testing.T) {
	baseDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(baseDir, "work"), 0o750); err != nil {
		t.Fatalf("mkdir work dir: %v", err)
	}
	chdir(t, t.TempDir())

	result, err := NewDefaultRegistry(baseDir).Probe(context.Background(), dest("cli-export", KindCLI, fmt.Sprintf(`{"command":%q,"args":["-test.run=TestHelperProcessCLIDestination","--",%q],"env":["GO_WANT_HELPER_PROCESS=1"],"working_dir":"./work"}`,
		os.Args[0], filepath.Join(t.TempDir(), "capture.json"))))
	if err != nil {
		t.Fatalf("probe cli destination: %v", err)
	}
	if !result.Reachable || !strings.Contains(result.Message, "cli_ready:") {
		t.Fatalf("relative working_dir not anchored to base dir: %+v", result)
	}
}
