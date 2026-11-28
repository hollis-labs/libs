package sqlitestore_test

import (
	"context"
	"path/filepath"
	"testing"

	chat "github.com/hollis-labs/libs/agent/chat"
	chatstream "github.com/hollis-labs/libs/ui/ui-go/chatstream"
)

// Compact deletes finished runs' deltas, and History and the stream read the same messages
// afterwards.
func TestCompactKeepsWhatClientsDraw(t *testing.T) {
	ctx := context.Background()
	svc, stop := service(t, filepath.Join(t.TempDir(), "chat.db"))
	defer stop()
	v, err := svc.EnsureConversation(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	att, _, err := svc.Attach(ctx, v.ConversationID, chat.RoleController, chat.StreamDeltas)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"hello", "tool"} {
		r, err := svc.SubmitAs(ctx, v.ConversationID, chat.Submission{Attachment: att.ID, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		readTo(t, svc, v.ConversationID, att.ID, chat.After(r.Cursor), func(ev chatstream.Event) bool { return ev.IsTerminal() })
	}
	before, err := svc.History(ctx, v.ConversationID, chat.HistoryOptions{Runs: 10})
	if err != nil {
		t.Fatal(err)
	}
	n, err := svc.Compact(ctx, v.ConversationID, chat.CompactOptions{})
	if err != nil || n == 0 {
		t.Fatalf("compact: %d %v", n, err)
	}
	after, err := svc.History(ctx, v.ConversationID, chat.HistoryOptions{Runs: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Events) != len(before.Events) || after.Head != before.Head {
		t.Fatalf("history changed: %d events (head %d) vs %d (head %d)", len(after.Events), after.Head, len(before.Events), before.Head)
	}
	all := readTo(t, svc, v.ConversationID, att.ID, chat.After(0), func(ev chatstream.Event) bool { return ev.Seq == before.Head })
	for _, ev := range all {
		if ev.Verb == chatstream.VerbPartDelta {
			t.Fatalf("a finished run's delta is still in the log: seq %d", ev.Seq)
		}
	}
	if again, _ := svc.Compact(ctx, v.ConversationID, chat.CompactOptions{}); again != 0 {
		t.Fatalf("second compact deleted %d", again)
	}
}
