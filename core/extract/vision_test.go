package extract

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type stubVision struct {
	backend string
	out     map[string]any
	err     error
	calls   int
}

func (s *stubVision) Backend() string { return s.backend }

func (s *stubVision) AnalyzeImage(context.Context, string, map[string]any) (map[string]any, error) {
	s.calls++
	return s.out, s.err
}

func TestNewVisionAnalyzer_Wiring(t *testing.T) {
	if NewVisionAnalyzer(nil, &stubVision{backend: "b"}, 0) != nil {
		t.Fatal("nil primary must yield nil")
	}
	primary := &stubVision{backend: "a"}
	if NewVisionAnalyzer(primary, nil, 0.5) != primary {
		t.Fatal("nil fallback must yield the primary")
	}
	if NewVisionAnalyzer(primary, &stubVision{backend: "a"}, 0.5) != primary {
		t.Fatal("same-backend fallback must yield the primary")
	}
	wrapped := NewVisionAnalyzer(primary, &stubVision{backend: "b"}, 0.5)
	if _, ok := wrapped.(*fallbackVisionAnalyzer); !ok || wrapped.Backend() != "a" {
		t.Fatalf("got %T backend %q, want fallback wrapper reporting the primary backend", wrapped, wrapped.Backend())
	}
}

func TestFallbackVisionAnalyzer_LowConfidenceUsesFallback(t *testing.T) {
	primary := &stubVision{backend: "a", out: map[string]any{"confidence": "0.2", "summary": "weak"}}
	fallback := &stubVision{backend: "b", out: map[string]any{"confidence": 0.9, "summary": "strong"}}
	out, err := NewVisionAnalyzer(primary, fallback, 0.5).AnalyzeImage(context.Background(), "x.png", nil)
	if err != nil || out["summary"] != "strong" || fallback.calls != 1 {
		t.Fatalf("got %v, %v (fallback calls %d); want the fallback result", out, err, fallback.calls)
	}
}

func TestFallbackVisionAnalyzer_ConfidentPrimarySkipsFallback(t *testing.T) {
	primary := &stubVision{backend: "a", out: map[string]any{"confidence": 0.8}}
	fallback := &stubVision{backend: "b"}
	if _, err := NewVisionAnalyzer(primary, fallback, 0.5).AnalyzeImage(context.Background(), "x.png", nil); err != nil || fallback.calls != 0 {
		t.Fatalf("err %v, fallback calls %d; want primary only", err, fallback.calls)
	}
	// minConfidence 0 disables the threshold: a missing confidence is fine.
	primary.out = map[string]any{}
	if _, err := NewVisionAnalyzer(primary, fallback, 0).AnalyzeImage(context.Background(), "x.png", nil); err != nil || fallback.calls != 0 {
		t.Fatalf("err %v, fallback calls %d; want primary only without a threshold", err, fallback.calls)
	}
}

func TestFallbackVisionAnalyzer_BothFail(t *testing.T) {
	fallbackErr := errors.New("fallback down")
	_, err := NewVisionAnalyzer(&stubVision{backend: "a", err: errors.New("primary down")}, &stubVision{backend: "b", err: fallbackErr}, 0).
		AnalyzeImage(context.Background(), "x.png", nil)
	if err == nil || !errors.Is(err, fallbackErr) || !strings.Contains(err.Error(), "primary a failed") {
		t.Fatalf("got %v; want combined error wrapping the fallback error", err)
	}
	_, err = NewVisionAnalyzer(&stubVision{backend: "a", out: map[string]any{}}, &stubVision{backend: "b", err: fallbackErr}, 0.5).
		AnalyzeImage(context.Background(), "x.png", nil)
	if err == nil || !strings.Contains(err.Error(), "below confidence threshold") {
		t.Fatalf("got %v; want threshold error", err)
	}
}
