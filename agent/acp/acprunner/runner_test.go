package acprunner_test

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	acp "github.com/hollis-labs/libs/agent/acp"
	"github.com/hollis-labs/libs/agent/acp/acprunner"
	"github.com/hollis-labs/libs/agent/acp/acptest"
	chat "github.com/hollis-labs/libs/agent/chat"
	"github.com/hollis-labs/libs/agent/chat/chattest"
	chatstream "github.com/hollis-labs/libs/ui/ui-go/chatstream"
)

func TestMain(m *testing.M) {
	acptest.Main()
	os.Exit(m.Run())
}

// echoRunner returns a Runner on a fresh echo agent process, and a function
// that kills the agent process it has running.
func echoRunner(t *testing.T) (*acprunner.Runner, func()) {
	t.Helper()
	store := t.TempDir()
	argv, env := acptest.EchoCommand(store)
	var procs []*acp.Process
	r := acprunner.New(acprunner.Config{
		Cwd:        t.TempDir(),
		MCPServers: []acp.MCPServer{{Name: "notes", Command: "notes-mcp"}},
		ClientInfo: &acp.Implementation{Name: "acprunner-test"},
		Start: func(context.Context) (acp.Transport, error) {
			cmd := exec.Command(argv[0], argv[1:]...)
			cmd.Env = append(os.Environ(), env...)
			cmd.Stderr = os.Stderr
			p, err := acp.StartProcess(cmd)
			if err == nil {
				procs = append(procs, p)
			}
			return p, err
		},
	})
	t.Cleanup(func() {
		_ = r.Close()
		for _, p := range procs {
			_ = p.Wait()
		}
	})
	kill := func() {
		p := procs[len(procs)-1]
		_ = p.Cmd.Process.Kill()
		_ = p.Wait()
	}
	return r, kill
}

func TestRunnerConformance(t *testing.T) {
	chattest.RunnerConformance(t, chattest.RunnerHarness{
		New: func(t *testing.T) chat.Runner {
			r, _ := echoRunner(t)
			return r
		},
		Text:         "hello",
		LongText:     acptest.PromptLong,
		ApprovalText: acptest.PromptPermission,
	})
}

func collect(t *testing.T, run chat.Run) []chatstream.Event {
	t.Helper()
	done := make(chan []chatstream.Event, 1)
	go func() {
		var evs []chatstream.Event
		for ev, err := range run.Events() {
			if err != nil {
				t.Errorf("Events: %v", err)
				break
			}
			evs = append(evs, ev)
		}
		done <- evs
	}()
	select {
	case evs := <-done:
		return evs
	case <-time.After(30 * time.Second):
		t.Fatal("the run did not end")
		return nil
	}
}

func text(evs []chatstream.Event) string {
	var s string
	for _, ev := range evs {
		if ev.Verb == chatstream.VerbPartDelta {
			s += ev.Text
		}
	}
	return s
}

func TestRunnerResumesAfterAgentRestart(t *testing.T) {
	r, kill := echoRunner(t)
	ctx := context.Background()
	turn := chat.Turn{ConversationID: "c1", RunID: "r1", Text: "one"}
	run, err := r.Start(ctx, turn)
	if err != nil {
		t.Fatal(err)
	}
	evs := collect(t, run)
	chattest.CheckRun(t, evs)
	if got := text(evs); got != "echo: one" {
		t.Fatalf("text = %q", got)
	}
	info, _ := r.Info(ctx, "c1")
	if info.RunnerRef == "" {
		t.Fatal("no RunnerRef after the first turn")
	}

	kill()

	turn.RunID, turn.Text = "r2", "two"
	run, err = r.Start(ctx, turn)
	if err != nil {
		t.Fatal(err)
	}
	evs = collect(t, run)
	chattest.CheckRun(t, evs)
	if got := text(evs); got != "echo: two" {
		t.Fatalf("text after restart = %q (%+v)", got, evs)
	}
	again, _ := r.Info(ctx, "c1")
	if again.RunnerRef != info.RunnerRef {
		t.Errorf("the session was replaced (%q -> %q), want it resumed", info.RunnerRef, again.RunnerRef)
	}
	select {
	case id := <-r.Replaced():
		t.Errorf("Replaced(%q) after a resumable restart", id)
	default:
	}
}

func TestRunnerDeniedApproval(t *testing.T) {
	r, _ := echoRunner(t)
	ctx := context.Background()
	run, err := r.Start(ctx, chat.Turn{ConversationID: "c1", RunID: "r1", Text: acptest.PromptPermission})
	if err != nil {
		t.Fatal(err)
	}
	var evs []chatstream.Event
	for ev, err := range run.Events() {
		if err != nil {
			t.Fatal(err)
		}
		evs = append(evs, ev)
		if ev.Verb == chatstream.VerbApprovalRequest {
			if err := run.Answer(ctx, ev.ApprovalID, chat.Decision{Allow: false}); err != nil {
				t.Fatal(err)
			}
			if err := run.Answer(ctx, ev.ApprovalID, chat.Decision{Allow: true, Scope: chat.ScopeOnce}); err == nil {
				t.Error("a second answer was accepted")
			}
		}
	}
	chattest.CheckRun(t, evs)
	if got := text(evs); got != "the tool was not allowed" {
		t.Errorf("text = %q", got)
	}
}
