package delivery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A fixed request shape for one service is a body template in destination
// config, with no Go code for that service.
func TestAPIExecutor_MessagingBodyAsTemplate(t *testing.T) {
	t.Setenv("DELIVERY_TEST_API_PASSWORD", "test-password")

	var (
		gotAuth string
		gotPath string
		gotType string
		gotBody map[string]any
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		gotType = r.Header.Get("Content-Type")
		defer r.Body.Close()
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	destination := dest("messaging-api", KindAPI, fmt.Sprintf(`{
		"base_url": %q,
		"path": "/api/messaging/send",
		"basic_auth_username": "delivery-bot",
		"basic_auth_password_env": "DELIVERY_TEST_API_PASSWORD",
		"body": {
			"FromSessionID": "sess-from",
			"FromAgentID": "pipeline",
			"ToSessionID": "sess-to",
			"ToAgentID": "user",
			"Channel": "inbox",
			"Kind": "notification",
			"Type": "status_update",
			"Subject": "[P] {{.Metadata.title}}",
			"Body": "{{.Body}}",
			"Metadata": "{{json .Metadata}}",
			"RegisterAs": "external"
		}
	}`, srv.URL))

	ref, err := APIExecutor{}.Execute(context.Background(), destination, testPayload())
	if err != nil {
		t.Fatalf("execute api destination: %v", err)
	}
	if !strings.HasPrefix(ref, "api:POST:"+srv.URL+"/api/messaging/send") {
		t.Fatalf("unexpected ref: %s", ref)
	}
	if gotPath != "/api/messaging/send" {
		t.Fatalf("unexpected api path: %s", gotPath)
	}
	if gotAuth == "" {
		t.Fatal("expected basic auth header")
	}
	if gotType != "application/json" {
		t.Fatalf("expected json content type, got %q", gotType)
	}
	if gotBody["FromSessionID"] != "sess-from" || gotBody["ToAgentID"] != "user" || gotBody["RegisterAs"] != "external" {
		t.Fatalf("unexpected literal fields: %#v", gotBody)
	}
	if gotBody["Subject"] != "[P] Session: roadmap-review" {
		t.Fatalf("unexpected Subject: %#v", gotBody["Subject"])
	}
	if bodyText, _ := gotBody["Body"].(string); !strings.Contains(bodyText, "# Session: roadmap-review") {
		t.Fatalf("expected payload body in Body: %s", bodyText)
	}
	var meta map[string]string
	if err := json.Unmarshal([]byte(gotBody["Metadata"].(string)), &meta); err != nil || meta["source_id"] != "session-123" {
		t.Fatalf("expected JSON-encoded metadata, got %#v (%v)", gotBody["Metadata"], err)
	}
}

// A new HTTP integration is config only.
func TestAPIExecutor_TemplatedBody(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	payload := testPayload()
	destination := dest("generic-webhook", KindAPI, fmt.Sprintf(`{
		"base_url": %q,
		"path": "/webhook",
		"body": {
			"item_id": "{{.Subject.ID}}",
			"revision": "{{.Subject.Revision}}",
			"title": "{{.Metadata.title | truncate 10}}",
			"payload": {"content": "{{.Body}}"}
		}
	}`, srv.URL))

	if _, err := (APIExecutor{}).Execute(context.Background(), destination, payload); err != nil {
		t.Fatalf("execute api destination: %v", err)
	}
	if gotBody["item_id"] != payload.Subject.ID || gotBody["revision"] != "3" {
		t.Fatalf("unexpected subject fields: %#v", gotBody)
	}
	if gotBody["title"] != "Session: r" {
		t.Fatalf("expected truncated title, got %#v", gotBody["title"])
	}
	inner, _ := gotBody["payload"].(map[string]any)
	if inner["content"] != string(payload.Body) {
		t.Fatalf("expected nested map field rendered from payload body, got %#v", inner)
	}
}

func TestAPIExecutor_RawPayloadBody(t *testing.T) {
	var gotType, gotMethod, gotHeader string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotType = r.Header.Get("Content-Type")
		gotMethod = r.Method
		gotHeader = r.Header.Get("X-Token")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	t.Setenv("DELIVERY_TEST_TOKEN", "tok")

	destination := dest("raw", KindAPI, fmt.Sprintf(`{"base_url":%q,"path":"/in","method":"put","headers":{"X-Token":"$DELIVERY_TEST_TOKEN"}}`, srv.URL))
	payload := testPayload()
	ref, err := APIExecutor{}.Execute(context.Background(), destination, payload)
	if err != nil {
		t.Fatal(err)
	}
	if ref != "api:PUT:"+srv.URL+"/in" {
		t.Fatalf("ref = %s", ref)
	}
	if gotMethod != http.MethodPut || gotType != "text/markdown" || string(gotBody) != string(payload.Body) || gotHeader != "tok" {
		t.Fatalf("got method=%s type=%s header=%s body=%q", gotMethod, gotType, gotHeader, gotBody)
	}
}

func TestAPIExecutor_StatusClassification(t *testing.T) {
	for _, tc := range []struct {
		status    int
		retryable bool
	}{{http.StatusBadRequest, false}, {http.StatusTooManyRequests, true}, {http.StatusServiceUnavailable, true}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
		}))
		_, err := APIExecutor{}.Execute(context.Background(), dest("x", KindAPI, fmt.Sprintf(`{"base_url":%q}`, srv.URL)), testPayload())
		srv.Close()
		if err == nil || IsRetryable(err) != tc.retryable {
			t.Fatalf("status %d: err=%v retryable=%v, want retryable=%v", tc.status, err, IsRetryable(err), tc.retryable)
		}
	}
	if _, err := (APIExecutor{}).Execute(context.Background(), dest("x", KindAPI, `{}`), testPayload()); err == nil || !strings.Contains(err.Error(), "missing base_url") {
		t.Fatalf("expected missing base_url, got %v", err)
	}
}

func TestCallbackExecutor_ForwardsGeneratorUnmodified(t *testing.T) {
	var (
		gotMethod  string
		gotPath    string
		gotBody    map[string]any
		gotHeaders http.Header
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotHeaders = r.Header.Clone()
		defer r.Body.Close()
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode callback body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	destination := dest("wake", KindCallback, fmt.Sprintf(`{"target":%q,"generator":"wiki_page::do-not-interpret-me"}`, srv.URL+"/agent/wake"))

	ref, err := CallbackExecutor{}.Execute(context.Background(), destination, testPayload())
	if err != nil {
		t.Fatalf("execute callback destination: %v", err)
	}
	if ref != "callback:"+srv.URL+"/agent/wake" {
		t.Fatalf("unexpected ref: %s", ref)
	}
	if gotMethod != http.MethodPost || gotPath != "/agent/wake" {
		t.Fatalf("unexpected request %s %s", gotMethod, gotPath)
	}
	if gotHeaders.Get("Content-Type") != "application/json" {
		t.Fatalf("expected json content-type, got %q", gotHeaders.Get("Content-Type"))
	}
	// The generator is forwarded byte for byte, "::" included: never parsed.
	if gotBody["generator"] != "wiki_page::do-not-interpret-me" {
		t.Fatalf("expected generator forwarded unmodified, got %#v", gotBody["generator"])
	}
	subject, _ := gotBody["subject"].(map[string]any)
	if subject["id"] != "item-123" || subject["revision"] != "3" {
		t.Fatalf("expected subject in callback body, got %#v", gotBody["subject"])
	}
	meta, _ := gotBody["metadata"].(map[string]any)
	if meta["source_id"] != "session-123" {
		t.Fatalf("expected metadata in callback body, got %#v", gotBody["metadata"])
	}
	if _, ok := gotBody["body"]; ok {
		t.Fatalf("callback must not send the payload body: %#v", gotBody)
	}
}

func TestCallbackExecutor_ServerErrorIsRetryable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	_, err := CallbackExecutor{}.Execute(context.Background(), dest("wake", KindCallback, fmt.Sprintf(`{"target":%q,"generator":"wiki_page"}`, srv.URL)), testPayload())
	if err == nil {
		t.Fatal("expected error for 503 response")
	}
	if !IsRetryable(err) {
		t.Fatalf("expected 5xx callback failure to be retryable, got %v", err)
	}
}

func TestCallbackExecutor_MissingTargetOrGenerator(t *testing.T) {
	if _, err := (CallbackExecutor{}).Execute(context.Background(), dest("no-target", KindCallback, `{"generator":"wiki_page"}`), testPayload()); err == nil || !strings.Contains(err.Error(), "missing target") {
		t.Fatalf("expected missing target error, got %v", err)
	}
	if _, err := (CallbackExecutor{}).Execute(context.Background(), dest("no-generator", KindCallback, `{"target":"https://wake.example.com/wake"}`), testPayload()); err == nil || !strings.Contains(err.Error(), "missing generator") {
		t.Fatalf("expected missing generator error, got %v", err)
	}
}

// The command reads the payload body on stdin and the subject from DELIVERY_* variables.
func TestCLIExecutor(t *testing.T) {
	capturePath := filepath.Join(t.TempDir(), "cli-payload.json")
	destination := dest("cli-export", KindCLI, fmt.Sprintf(`{
		"command": %q,
		"args": ["-test.run=TestHelperProcessCLIDestination", "--", %q],
		"env": ["GO_WANT_HELPER_PROCESS=1"]
	}`, os.Args[0], capturePath))

	payload := testPayload()
	ref, err := CLIExecutor{}.Execute(context.Background(), destination, payload)
	if err != nil {
		t.Fatalf("execute cli destination: %v", err)
	}
	if ref != "cli-ref:session-123" {
		t.Fatalf("unexpected cli ref: %s", ref)
	}
	raw, err := os.ReadFile(capturePath)
	if err != nil {
		t.Fatalf("read cli capture: %v", err)
	}
	var got map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode cli capture: %v", err)
	}
	if got["stdin"] != string(payload.Body) {
		t.Fatalf("expected payload body on stdin, got %q", got["stdin"])
	}
	if got["destination"] != "cli-export" || got["subject_id"] != "item-123" || got["revision"] != "3" || got["media_type"] != "text/markdown" {
		t.Fatalf("unexpected DELIVERY_* env: %#v", got)
	}
}

func TestCLIExecutor_FailureIsRetryable(t *testing.T) {
	capturePath := filepath.Join(t.TempDir(), "cli-payload.json")
	destination := dest("cli-export", KindCLI, fmt.Sprintf(`{
		"command": %q,
		"args": ["-test.run=TestHelperProcessCLIDestination", "--", %q],
		"env": ["GO_WANT_HELPER_PROCESS=1", "HELPER_FAIL=1"]
	}`, os.Args[0], capturePath))
	_, err := CLIExecutor{}.Execute(context.Background(), destination, testPayload())
	if err == nil || !IsRetryable(err) || strings.Contains(err.Error(), "helper asked to fail") || !strings.Contains(err.Error(), "exit status 3") {
		t.Fatalf("expected retryable failure with the exit status and without stderr, got %v", err)
	}
	// stderr_in_error opts in to the first line of stderr.
	var cfg map[string]any
	_ = json.Unmarshal(destination.Config, &cfg)
	cfg["stderr_in_error"] = true
	destination.Config, _ = json.Marshal(cfg)
	_, err = CLIExecutor{}.Execute(context.Background(), destination, testPayload())
	if err == nil || !strings.Contains(err.Error(), "helper asked to fail") {
		t.Fatalf("expected stderr with stderr_in_error, got %v", err)
	}
}

// A relative working_dir resolves under BaseDir, not the working directory.
func TestCLIExecutor_AnchorsRelativeWorkingDirToBaseDir(t *testing.T) {
	baseDir := t.TempDir()
	workDir := filepath.Join(baseDir, "work")
	if err := os.MkdirAll(workDir, 0o750); err != nil {
		t.Fatalf("mkdir work dir: %v", err)
	}
	wantWD, err := filepath.EvalSymlinks(workDir)
	if err != nil {
		t.Fatalf("resolve work dir: %v", err)
	}
	// Run from a working directory that is deliberately not baseDir.
	chdir(t, t.TempDir())

	capturePath := filepath.Join(baseDir, "cli-payload.json")
	cwdCapturePath := filepath.Join(baseDir, "cli-cwd.txt")
	destination := dest("cli-export", KindCLI, fmt.Sprintf(`{
		"command": %q,
		"args": ["-test.run=TestHelperProcessCLIDestination", "--", %q],
		"env": ["GO_WANT_HELPER_PROCESS=1", "CWD_CAPTURE_PATH=%s"],
		"working_dir": "./work"
	}`, os.Args[0], capturePath, cwdCapturePath))

	if _, err := (CLIExecutor{BaseDir: baseDir}).Execute(context.Background(), destination, testPayload()); err != nil {
		t.Fatalf("execute cli destination: %v", err)
	}
	gotWDRaw, err := os.ReadFile(cwdCapturePath)
	if err != nil {
		t.Fatalf("read cwd capture: %v", err)
	}
	gotWD, err := filepath.EvalSymlinks(strings.TrimSpace(string(gotWDRaw)))
	if err != nil {
		t.Fatalf("resolve captured cwd: %v", err)
	}
	if gotWD != wantWD {
		t.Fatalf("relative working_dir not anchored to base dir: got %s, want %s", gotWD, wantWD)
	}
}

func TestFileExecutor_AnchorsRelativeRootToBaseDir(t *testing.T) {
	baseDir := t.TempDir()
	cwd := t.TempDir()
	chdir(t, cwd)

	destination := dest("corpus", KindFile, `{"root":"./corpus","path_template":"{path:canonical_path}","file_name":"fragment.md"}`)
	payload := testPayload()
	payload.Metadata["canonical_path"] = "fragments/manual/note/abc"

	ref, err := FileExecutor{BaseDir: baseDir}.Execute(context.Background(), destination, payload)
	if err != nil {
		t.Fatalf("execute file destination: %v", err)
	}
	want := filepath.Join(baseDir, "corpus", "fragments", "manual", "note", "abc", "fragment.md")
	if ref != want {
		t.Fatalf("relative root not anchored to base dir: got %s, want %s", ref, want)
	}
	if _, err := os.Stat(filepath.Join(cwd, "corpus")); !os.IsNotExist(err) {
		t.Fatalf("expected no corpus dir under working directory, got err=%v", err)
	}
	raw, err := os.ReadFile(ref)
	if err != nil || string(raw) != string(payload.Body) {
		t.Fatalf("expected payload body written, got %q (%v)", raw, err)
	}
}

// Path tokens come from payload metadata; deriving them is the caller's job.
func TestFileExecutor_PathTemplate(t *testing.T) {
	tempDir := t.TempDir()
	destination := dest("templated-file", KindFile, fmt.Sprintf(`{"root":%q,"path_template":"docs/references/{platform}/{ref_name}"}`, filepath.Join(tempDir, "ffs")))
	payload := testPayload()
	payload.Metadata["platform"] = "GitHub"
	payload.Metadata["ref_name"] = "Session: roadmap-review"

	ref, err := FileExecutor{}.Execute(context.Background(), destination, payload)
	if err != nil {
		t.Fatalf("execute templated file destination: %v", err)
	}
	expected := filepath.Join(tempDir, "ffs", "docs", "references", "github", "session-roadmap-review", "payload.md")
	if ref != expected {
		t.Fatalf("unexpected templated path: %s", ref)
	}
}

func TestFileExecutor_DefaultsAndEscapes(t *testing.T) {
	root := filepath.Join(t.TempDir(), "out")
	payload := testPayload()
	payload.MediaType = "application/json; charset=utf-8"
	ref, err := FileExecutor{}.Execute(context.Background(), dest("d", KindFile, fmt.Sprintf(`{"root":%q}`, root)), payload)
	if err != nil {
		t.Fatal(err)
	}
	if ref != filepath.Join(root, "item-123", "payload.json") {
		t.Fatalf("unexpected default path: %s", ref)
	}
	payload.Metadata["p"] = "../../escape"
	if _, err := (FileExecutor{}).Execute(context.Background(), dest("d", KindFile, fmt.Sprintf(`{"root":%q,"path_template":"{path:p}"}`, root)), payload); err == nil || !strings.Contains(err.Error(), "escapes root") {
		t.Fatalf("expected escape error, got %v", err)
	}
	if _, err := (FileExecutor{}).Execute(context.Background(), dest("d", KindFile, fmt.Sprintf(`{"root":%q,"file_name":"../x"}`, root)), payload); err == nil {
		t.Fatal("expected file_name with a separator to fail")
	}
	if _, err := (FileExecutor{}).Execute(context.Background(), dest("d", KindFile, `{}`), payload); err == nil || !strings.Contains(err.Error(), "missing root") {
		t.Fatalf("expected missing root, got %v", err)
	}
}
