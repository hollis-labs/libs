package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	chatstream "github.com/hollis-labs/libs/ui/ui-go/chatstream"
	"github.com/hollis-labs/libs/ui/ui-go/chatstream/hubbind"
	streamhub "github.com/hollis-labs/libs/ui/ui-go/streamhub"
)

// History is a window of a conversation's log, whole runs at a time, so a client can draw
// the recent part of a long conversation at once and read older parts on demand instead of
// replaying the whole log through the event stream.
//
// A client reads History (Before 0) to draw the latest runs, then follows the stream with
// after=Head. Scrolling back, it reads History with Before set to the From of the oldest
// window it has. Deltas are left out (the parts' final text carries the content), except
// for the run still going, so a client that joins mid-run sees what was streamed so far.
type History struct {
	Events []chatstream.Event `json:"events"`
	// From is the seq of the first event in the window (a run.start); 0 when empty.
	From uint64 `json:"from"`
	// Head is the log's head when the window was read: follow the stream after it.
	Head uint64 `json:"head"`
	// More says there are older runs before From.
	More bool `json:"more"`
}

// HistoryOptions says which window to read.
type HistoryOptions struct {
	// Before: only events with a seq below it. 0 means the head (the latest window).
	Before uint64
	// Runs is how many runs to return, newest last. 0 means DefaultHistoryRuns.
	Runs int
	// Through, when set, widens the window back to the run holding this seq (a search hit),
	// whatever Runs says.
	Through uint64
}

// DefaultHistoryRuns is the window a History read returns when Runs is 0.
const DefaultHistoryRuns = 13

// MaxHistoryRuns bounds one History read.
const MaxHistoryRuns = 500

// History reads a window of the conversation's log: see History.
func (s *Service) History(ctx context.Context, conversationID string, o HistoryOptions) (History, error) {
	if o.Runs <= 0 {
		o.Runs = DefaultHistoryRuns
	}
	if o.Runs > MaxHistoryRuns {
		o.Runs = MaxHistoryRuns
	}
	out := History{Events: []chatstream.Event{}} // an empty window is [], not null
	var active string
	err := s.with(ctx, conversationID, func(c *conv, _ Conversation) error {
		if c.run != nil {
			active = c.run.id
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	h, err := s.cfg.Log.Head(ctx, conversationID)
	if err != nil {
		return out, fmt.Errorf("chat: read log head: %w", err)
	}
	out.Head = uint64(h.Latest)
	before := o.Before
	if before == 0 || before > out.Head+1 {
		before = out.Head + 1
	}

	// Pass 1: where each run starts, below Before.
	var starts []uint64
	for rec, err := range s.cfg.Log.After(ctx, conversationID, h.PrunedThrough) {
		if err != nil {
			if errors.Is(err, streamhub.ErrGap) {
				continue
			}
			return out, fmt.Errorf("chat: read log: %w", err)
		}
		if uint64(rec.Seq) >= before {
			break
		}
		if rec.Name == string(chatstream.VerbRunStart) {
			starts = append(starts, uint64(rec.Seq))
		}
	}
	if len(starts) == 0 {
		return out, nil
	}
	first := len(starts) - o.Runs
	if first < 0 {
		first = 0
	}
	if o.Through > 0 {
		for first > 0 && starts[first] > o.Through {
			first--
		}
	}
	out.From, out.More = starts[first], first > 0

	// Pass 2: the window's events.
	keep := deltaFilter(StreamDeltas, streamhub.Seq(out.Head), active)
	for rec, err := range s.cfg.Log.After(ctx, conversationID, streamhub.Seq(out.From-1)) {
		if err != nil {
			if errors.Is(err, streamhub.ErrGap) {
				continue
			}
			return out, fmt.Errorf("chat: read log: %w", err)
		}
		if uint64(rec.Seq) >= before {
			break
		}
		if !keep(rec) {
			continue
		}
		ev, err := hubbind.Decode(rec)
		if err != nil {
			return out, fmt.Errorf("chat: decode event: %w", err)
		}
		out.Events = append(out.Events, ev)
	}
	return out, nil
}

// SearchHit is one finished part whose text matched a search.
type SearchHit struct {
	Seq     uint64 `json:"seq"`
	RunID   string `json:"run_id"`
	RunSeq  uint64 `json:"run_seq"`
	Snippet string `json:"snippet"`
}

// MaxSearchHits bounds one Search.
const MaxSearchHits = 100

// Search finds the finished parts (messages, tool results) whose text holds q, ignoring
// case, newest first, at most limit (0: 50). RunSeq is where each hit's run starts: read
// History with Through set to it to show the hit.
func (s *Service) Search(ctx context.Context, conversationID, q string, limit int) ([]SearchHit, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, invalid("q is empty")
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > MaxSearchHits {
		limit = MaxSearchHits
	}
	if err := s.with(ctx, conversationID, func(*conv, Conversation) error { return nil }); err != nil {
		return nil, err
	}
	h, err := s.cfg.Log.Head(ctx, conversationID)
	if err != nil {
		return nil, fmt.Errorf("chat: read log head: %w", err)
	}
	needle := strings.ToLower(q)
	var hits []SearchHit
	var runSeq uint64
	for rec, err := range s.cfg.Log.After(ctx, conversationID, h.PrunedThrough) {
		if err != nil {
			if errors.Is(err, streamhub.ErrGap) {
				continue
			}
			return nil, fmt.Errorf("chat: read log: %w", err)
		}
		switch rec.Name {
		case string(chatstream.VerbRunStart):
			runSeq = uint64(rec.Seq)
			continue
		case string(chatstream.VerbPartEnd):
		default:
			continue
		}
		if !strings.Contains(strings.ToLower(string(rec.Data)), needle) {
			continue // cheap test first: most parts do not match
		}
		ev, err := hubbind.Decode(rec)
		if err != nil || ev.Final == nil {
			continue
		}
		text := finalText(ev.Final)
		i := strings.Index(strings.ToLower(text), needle)
		if i < 0 {
			continue
		}
		hits = append(hits, SearchHit{Seq: ev.Seq, RunID: ev.RunID, RunSeq: runSeq, Snippet: snippet(text, i, len(q))})
	}
	// newest first
	for i, j := 0, len(hits)-1; i < j; i, j = i+1, j-1 {
		hits[i], hits[j] = hits[j], hits[i]
	}
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

// finalText is a finished part's text.
func finalText(raw []byte) string {
	var f struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return ""
	}
	return f.Text
}

// snippet is up to 80 runes either side of the match.
func snippet(text string, at, n int) string {
	const span = 80
	start, end := at, at+n
	for k := 0; k < span && start > 0; k++ {
		_, size := utf8.DecodeLastRuneInString(text[:start])
		start -= size
	}
	for k := 0; k < span && end < len(text); k++ {
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}
	out := strings.Join(strings.Fields(text[start:end]), " ")
	if start > 0 {
		out = "…" + out
	}
	if end < len(text) {
		out += "…"
	}
	return out
}
