package chat_test

import (
	"fmt"
	"net/http"
	"testing"

	chat "github.com/hollis-labs/libs/agent/chat"
)

// History reads whole runs, newest last, without deltas; older windows chain by From; a
// search hit names the run to widen back to.
func TestHistoryWindowsAndSearch(t *testing.T) {
	e := newEnv(t)
	conv := e.conversation()
	a := e.attach(conv, chat.RoleController, chat.StreamDeltas)
	s := e.stream(conv, a, "0")
	var runs []string
	for i := 1; i <= 5; i++ {
		run, _ := e.submit(conv, a, fmt.Sprintf("turn number %d", i))
		runs = append(runs, run)
		s.until(terminal)
	}
	s.close()

	latest := e.must(http.StatusOK, "GET", "/conversations/"+conv+"/history?runs=2", nil)
	evs := latest["events"].([]any)
	first, last := evs[0].(map[string]any), evs[len(evs)-1].(map[string]any)
	if first["verb"] != "run.start" || first["run_id"] != runs[3] || last["run_id"] != runs[4] || latest["more"] != true {
		t.Fatalf("latest window: first %v last %v more %v", first, last, latest["more"])
	}
	if uint64(latest["head"].(float64)) != e.head(conv) {
		t.Fatalf("head = %v, want %d", latest["head"], e.head(conv))
	}
	for _, x := range evs {
		if x.(map[string]any)["verb"] == "part.delta" {
			t.Fatal("a finished run's deltas are in the history")
		}
	}

	from := uint64(latest["from"].(float64))
	older := e.must(http.StatusOK, "GET", fmt.Sprintf("/conversations/%s/history?before=%d&runs=10", conv, from), nil)
	oev := older["events"].([]any)
	if older["more"] != false || oev[0].(map[string]any)["run_id"] != runs[0] || oev[len(oev)-1].(map[string]any)["run_id"] != runs[2] {
		t.Fatalf("older window: more %v, first %v", older["more"], oev[0])
	}

	found := e.must(http.StatusOK, "GET", "/conversations/"+conv+"/search?q=NUMBER%202", nil)
	hits := found["hits"].([]any)
	if len(hits) != 2 || hits[1].(map[string]any)["snippet"] != "turn number 2" || hits[0].(map[string]any)["run_id"] != runs[1] {
		t.Fatalf("search hits = %v", hits)
	}
	runSeq := uint64(hits[0].(map[string]any)["run_seq"].(float64))
	wide := e.must(http.StatusOK, "GET", fmt.Sprintf("/conversations/%s/history?runs=1&through=%d", conv, runSeq), nil)
	if wide["events"].([]any)[0].(map[string]any)["run_id"] != runs[1] {
		t.Fatalf("through widens back to the hit's run: %v", wide["events"].([]any)[0])
	}
	e.wantCode(http.StatusBadRequest, "invalid_request", "GET", "/conversations/"+conv+"/search?q=", nil)
}

func TestHistoryOfAnEmptyConversationIsAnEmptyList(t *testing.T) {
	e := newEnv(t)
	conv := e.conversation()
	out := e.must(http.StatusOK, "GET", "/conversations/"+conv+"/history", nil)
	if evs, ok := out["events"].([]any); !ok || len(evs) != 0 {
		t.Fatalf("events = %#v, want []", out["events"])
	}
}
