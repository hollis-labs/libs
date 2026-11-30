package extract

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type stubOCR struct{ text string }

func (s stubOCR) Recognize(context.Context, string) (string, string, error) {
	if s.text == "" {
		return "", "", errors.New("no text")
	}
	return s.text, "stub", nil
}

func TestExtract_NoInput(t *testing.T) {
	if _, err := New(Config{}).Extract(context.Background(), Input{}); !errors.Is(err, ErrNoInput) {
		t.Fatalf("err = %v, want ErrNoInput", err)
	}
}

func TestExtract_BytesHTMLUsesArticleAndEntities(t *testing.T) {
	body := []byte(`<!doctype html><html><head><title>Model Notes</title></head><body><article><h1>Notes</h1><p>We compared gpt-4o against llama3.1 running in ollama on this machine.</p><p>Both ran well.</p></article></body></html>`)
	out, err := New(Config{}).Extract(context.Background(), Input{Bytes: body, MIME: "text/html; charset=utf-8", URL: "https://example.com/a"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Title != "Model Notes" || !strings.Contains(out.Text, "gpt-4o") {
		t.Fatalf("unexpected result: %+v", out)
	}
	want := map[string]bool{"model/gpt-4o": false, "model/llama3.1": false, "tool/ollama": false}
	for _, e := range out.Entities {
		if _, ok := want[e.Kind+"/"+e.Value]; ok {
			want[e.Kind+"/"+e.Value] = true
		}
	}
	for k, seen := range want {
		if !seen {
			t.Fatalf("missing entity %s in %+v", k, out.Entities)
		}
	}
}

func TestExtract_BytesPDF(t *testing.T) {
	body, err := os.ReadFile("testdata/sample.pdf")
	if err != nil {
		t.Fatal(err)
	}
	out, err := New(Config{}).Extract(context.Background(), Input{Bytes: body, MIME: "application/pdf"})
	if err != nil || !strings.Contains(out.Text, "This is a heading") {
		t.Fatalf("got %+v, %v", out, err)
	}
}

func TestExtract_BytesMarkdownGoesThroughTempFile(t *testing.T) {
	raw := []byte("---\ntitle: Frontmatter Title\n---\n\nBody text.\n")
	out, err := New(Config{}).Extract(context.Background(), Input{Bytes: raw, MIME: "text/markdown"})
	if err != nil || out.Title != "Frontmatter Title" || out.Metadata["extractor"] != "markdown_frontmatter" {
		t.Fatalf("got %+v, %v", out, err)
	}
}

func TestExtract_PathImageUsesOCRAndVisionPorts(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "shot.png")
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aGxQAAAAASUVORK5CYII=")
	if err := os.WriteFile(path, png, 0o600); err != nil {
		t.Fatal(err)
	}
	vision := &stubVision{backend: "stub-vision", out: map[string]any{"summary": "a diagram"}}
	out, err := New(Config{OCR: stubOCR{text: "label text"}, Vision: vision}).Extract(context.Background(), Input{Path: path, MIME: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "label text" || out.Metadata["ocr_extractor"] != "stub" {
		t.Fatalf("OCR port not used: %+v", out)
	}
	analysis, ok := out.Metadata["vision"].(map[string]any)
	if !ok || analysis["summary"] != "a diagram" || out.Metadata["vision_backend"] != "stub-vision" || vision.calls != 1 {
		t.Fatalf("vision port not used: %+v", out.Metadata)
	}
}

func TestExtract_URLUsesLinkProvider(t *testing.T) {
	link := &stubLinkProvider{backend: "stub", out: LinkContent{FinalURL: "https://example.com/final", Title: "T", Summary: "S", Text: "body", Metadata: map[string]any{"status_code": 200}}}
	out, err := New(Config{Link: link}).Extract(context.Background(), Input{URL: "https://example.com/start"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Title != "T" || out.Text != "body" || out.Metadata["extractor"] != "link:stub" || out.Metadata["final_url"] != "https://example.com/final" || out.Metadata["status_code"] != 200 {
		t.Fatalf("unexpected result: %+v", out)
	}
}

func TestExtract_URLYouTubeUsesCaptions(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/watch"):
			_, _ = w.Write([]byte(`"title":"V" "shortDescription":"D" "captionTracks":[{"baseUrl":"` + srv.URL + `/c.xml"}]`))
		case strings.HasPrefix(r.URL.Path, "/oembed"):
			_, _ = w.Write([]byte(`{"title":"V","author_name":"A"}`))
		default:
			_, _ = w.Write([]byte(`<transcript><text>caption words</text></transcript>`))
		}
	}))
	defer srv.Close()
	defer setYouTubeBaseURLsForTest(srv.URL+"/watch?v=%s", srv.URL+"/oembed?v=%s")()
	link := &stubLinkProvider{backend: "stub"}
	out, err := New(Config{Link: link, HTTPClient: srv.Client()}).Extract(context.Background(), Input{URL: "https://youtu.be/xyz"})
	if err != nil || !strings.Contains(out.Text, "caption words") || link.calls != 0 {
		t.Fatalf("got %+v, %v (link calls %d)", out, err, link.calls)
	}
}

func TestExtractEntities_RulesAndShared(t *testing.T) {
	rules := EntityRules{KnownTools: []string{"widget"}, StrongTools: []string{"widget"}}
	left := ExtractEntities(rules, "Widget runs claude-3-7-sonnet", "and plain claude")
	if len(left) != 2 || left[0].Kind != "model" || left[0].Value != "claude-3-7-sonnet" || left[0].Confidence != 0.9 ||
		left[1].Kind != "tool" || left[1].Value != "widget" || left[1].Confidence != 0.84 {
		t.Fatalf("unexpected entities: %+v", left)
	}
	right := ExtractEntities(rules, "widget only")
	shared := SharedByKind(left, right)
	if len(shared) != 1 || len(shared["tool"]) != 1 || shared["tool"][0] != "widget" {
		t.Fatalf("unexpected shared: %+v", shared)
	}
	if got := ExtractEntities(DefaultEntityRules(), "nothing to see"); len(got) != 0 {
		t.Fatalf("unexpected entities: %+v", got)
	}
}

func TestOCRChain_FirstSuccessWins(t *testing.T) {
	text, engine, err := OCRChain{stubOCR{}, stubOCR{text: "second"}}.Recognize(context.Background(), "x.png")
	if err != nil || text != "second" || engine != "stub" {
		t.Fatalf("got %q %q %v", text, engine, err)
	}
	if _, _, err := (OCRChain{}).Recognize(context.Background(), "x.png"); err == nil {
		t.Fatal("empty chain must fail")
	}
}
