package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	chatstream "github.com/hollis-labs/libs/ui/ui-go/chatstream"
	streamhub "github.com/hollis-labs/libs/ui/ui-go/streamhub"
)

// Compactor is an optional extension of the Log: it deletes chosen records of a stream. The
// cursor space keeps its holes (a reader skips them); Head is unchanged.
type Compactor interface {
	Delete(ctx context.Context, stream string, seqs []streamhub.Seq) (int, error)
}

// ErrNoCompaction is returned by Compact when the Log cannot delete records.
var ErrNoCompaction = errors.New("chat: this log cannot compact (no Compactor)")

// CompactOptions says what Compact may drop besides finished runs' deltas.
type CompactOptions struct {
	// DropActivity drops a finished run's activity events of the kinds it returns true for
	// (for example a runner's raw protocol echoes that no client reads). Nil keeps them all.
	DropActivity func(kind string) bool
}

// Compact shrinks a conversation's log without changing what any client draws: it deletes
// the part.delta events of finished runs (every part.end carries the part's whole content in
// final, see Finalizer; History and the event stream already leave those deltas out) and
// the activity events o.DropActivity names. The run still going is left whole. It returns
// how many records it deleted.
func (s *Service) Compact(ctx context.Context, conversationID string, o CompactOptions) (int, error) {
	del, ok := s.cfg.Log.(Compactor)
	if !ok {
		return 0, ErrNoCompaction
	}
	var active string
	if err := s.with(ctx, conversationID, func(c *conv, _ Conversation) error {
		if c.run != nil {
			active = c.run.id
		}
		return nil
	}); err != nil {
		return 0, err
	}
	h, err := s.cfg.Log.Head(ctx, conversationID)
	if err != nil {
		return 0, fmt.Errorf("chat: read log head: %w", err)
	}
	var drop []streamhub.Seq
	total := 0
	flush := func() error {
		if len(drop) == 0 {
			return nil
		}
		n, err := del.Delete(ctx, conversationID, drop)
		total += n
		drop = drop[:0]
		return err
	}
	for rec, err := range s.cfg.Log.After(ctx, conversationID, h.PrunedThrough) {
		if err != nil {
			if errors.Is(err, streamhub.ErrGap) {
				continue
			}
			return total, fmt.Errorf("chat: read log: %w", err)
		}
		delta := rec.Name == string(chatstream.VerbPartDelta)
		act := rec.Name == string(chatstream.VerbActivity) && o.DropActivity != nil
		if !delta && !act {
			continue
		}
		var e struct {
			RunID string `json:"run_id"`
			Kind  string `json:"kind"`
		}
		if json.Unmarshal(rec.Data, &e) != nil || e.RunID == "" || e.RunID == active {
			continue
		}
		if act && !o.DropActivity(e.Kind) {
			continue
		}
		drop = append(drop, rec.Seq)
		if len(drop) >= 500 {
			if err := flush(); err != nil {
				return total, err
			}
		}
	}
	return total, flush()
}
