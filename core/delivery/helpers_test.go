package delivery

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"testing"
	"time"
)

func testPayload() Payload {
	return Payload{
		Subject:   Subject{ID: "item-123", Revision: "3"},
		MediaType: "text/markdown",
		Body:      []byte("# Session: roadmap-review\n\nThe roadmap starts with deterministic ingest and search.\n"),
		Metadata: map[string]string{
			"title":       "Session: roadmap-review",
			"source":      "chat",
			"source_type": "session",
			"source_id":   "session-123",
		},
	}
}

func dest(name, kind, config string) Destination {
	return Destination{Name: name, Kind: kind, Config: json.RawMessage(config)}
}

// TestHelperProcessCLIDestination is re-executed as the "cli" destination's
// command. It writes stdin and its environment's DELIVERY_* values to the
// capture path after "--" and prints a reference.
func TestHelperProcessCLIDestination(t *testing.T) {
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
	if cwdCapturePath := os.Getenv("CWD_CAPTURE_PATH"); cwdCapturePath != "" {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
			os.Exit(1)
		}
		if err := os.WriteFile(cwdCapturePath, []byte(wd), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
			os.Exit(1)
		}
	}
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
	out, _ := json.Marshal(map[string]string{
		"stdin":       string(raw),
		"destination": os.Getenv("DELIVERY_DESTINATION"),
		"subject_id":  os.Getenv("DELIVERY_SUBJECT_ID"),
		"revision":    os.Getenv("DELIVERY_SUBJECT_REVISION"),
		"media_type":  os.Getenv("DELIVERY_MEDIA_TYPE"),
		"secret":      os.Getenv("DELIVERY_TEST_SECRET"),
		"passed":      os.Getenv("DELIVERY_TEST_PASSED"),
	})
	if err := os.WriteFile(capturePath, out, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
	if d, err := time.ParseDuration(os.Getenv("HELPER_SLEEP")); err == nil {
		time.Sleep(d)
	}
	if os.Getenv("HELPER_FAIL") == "1" {
		fmt.Fprintln(os.Stderr, "helper asked to fail")
		os.Exit(3)
	}
	fmt.Fprintln(os.Stdout, "cli-ref:session-123")
	os.Exit(0)
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })
}
