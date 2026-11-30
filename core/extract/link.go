package extract

import (
	"context"
	"fmt"
)

// LinkContent is the normalized result of fetching and enriching a URL.
type LinkContent struct {
	FinalURL string
	Title    string
	Summary  string
	Text     string
	Metadata map[string]any
	Blocked  bool
}

// LinkProvider fetches and enriches content for a URL. It is the port for URL
// fetching: [NewLocalLinkProvider] is the built-in backend, and an application
// wires any other backend (a model-backed or hosted scraper reached through its
// own gateway) by implementing this interface.
type LinkProvider interface {
	Backend() string
	Fetch(ctx context.Context, rawURL string) (LinkContent, error)
}

// NewLinkProvider combines a primary backend with an optional fallback. The
// fallback is tried when the primary errors or reports [LinkContent.Blocked].
// A nil primary yields nil; a nil fallback, or one with the same backend name,
// yields the primary unchanged.
func NewLinkProvider(primary, fallback LinkProvider) LinkProvider {
	if primary == nil {
		return nil
	}
	if fallback == nil || fallback.Backend() == primary.Backend() {
		return primary
	}
	return &fallbackLinkProvider{
		primary:  primary,
		fallback: fallback,
	}
}

// fallbackLinkProvider retries the fallback backend when the primary backend errors or
// reports the fetch as blocked. Mirrors fallbackVisionAnalyzer.
type fallbackLinkProvider struct {
	primary  LinkProvider
	fallback LinkProvider
}

func (p *fallbackLinkProvider) Backend() string {
	return p.primary.Backend()
}

func (p *fallbackLinkProvider) Fetch(ctx context.Context, rawURL string) (LinkContent, error) {
	out, err := p.primary.Fetch(ctx, rawURL)
	if err == nil && !out.Blocked {
		return out, nil
	}
	fallbackOut, fallbackErr := p.fallback.Fetch(ctx, rawURL)
	if fallbackErr == nil {
		return fallbackOut, nil
	}
	if err != nil {
		return LinkContent{}, fmt.Errorf("primary %s failed: %v; fallback %s failed: %w", p.primary.Backend(), err, p.fallback.Backend(), fallbackErr)
	}
	return LinkContent{}, fmt.Errorf("primary %s reported blocked content; fallback %s failed: %w", p.primary.Backend(), p.fallback.Backend(), fallbackErr)
}
