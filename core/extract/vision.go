package extract

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// VisionAnalyzer describes an image with a vision model. It is the provider
// port for model-backed image analysis: this package carries no model client,
// and the application wires one (for example through its LLM gateway).
//
// current holds the deterministic metadata already extracted for the image
// (format, dimensions, OCR status and text preview) so the model can use it.
// The returned map is the analysis; a "confidence" entry, when present, is
// read by [NewVisionAnalyzer] to decide on a fallback.
type VisionAnalyzer interface {
	Backend() string
	AnalyzeImage(ctx context.Context, path string, current map[string]any) (map[string]any, error)
}

// NewVisionAnalyzer combines a primary analyzer with an optional fallback. The
// fallback is tried when the primary errors or, with minConfidence > 0, when the
// primary's result has no confidence or one below minConfidence. A nil primary
// yields nil; a nil fallback, or one with the same backend name, yields the
// primary unchanged.
func NewVisionAnalyzer(primary, fallback VisionAnalyzer, minConfidence float64) VisionAnalyzer {
	if primary == nil {
		return nil
	}
	if fallback == nil || fallback.Backend() == primary.Backend() {
		return primary
	}
	return &fallbackVisionAnalyzer{
		primary:       primary,
		fallback:      fallback,
		minConfidence: minConfidence,
	}
}

type fallbackVisionAnalyzer struct {
	primary       VisionAnalyzer
	fallback      VisionAnalyzer
	minConfidence float64
}

func (a *fallbackVisionAnalyzer) Backend() string {
	return a.primary.Backend()
}

func (a *fallbackVisionAnalyzer) AnalyzeImage(ctx context.Context, path string, current map[string]any) (map[string]any, error) {
	out, err := a.primary.AnalyzeImage(ctx, path, current)
	if err == nil && !needsFallback(out, a.minConfidence) {
		return out, nil
	}
	fallbackOut, fallbackErr := a.fallback.AnalyzeImage(ctx, path, current)
	if fallbackErr == nil {
		return fallbackOut, nil
	}
	if err != nil {
		return nil, fmt.Errorf("primary %s failed: %v; fallback %s failed: %w", a.primary.Backend(), err, a.fallback.Backend(), fallbackErr)
	}
	return nil, fmt.Errorf("primary %s fell below confidence threshold; fallback %s failed: %w", a.primary.Backend(), a.fallback.Backend(), fallbackErr)
}

func needsFallback(out map[string]any, min float64) bool {
	if min <= 0 {
		return false
	}
	raw, ok := out["confidence"]
	if !ok {
		return true
	}
	conf, ok := visionConfidence(raw)
	if !ok {
		return true
	}
	return conf < min
}

func visionConfidence(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}
