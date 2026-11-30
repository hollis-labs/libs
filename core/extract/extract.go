package extract

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Input is what to extract from: exactly one of Bytes, Path or URL carries the
// content. MIME is the media type when known. With Bytes, URL may be set as
// the content's source address (it is then recorded, not fetched). Kind is an
// optional hint for local files (see [ExtractLocalAttachment]).
type Input struct {
	Bytes []byte
	Path  string
	URL   string
	MIME  string
	Kind  string
}

// Asset is a media object an extractor found alongside the text, such as an
// image or a subtitle track. The built-in extractors report none yet; the
// field is part of the contract so extractors that do find assets can return
// them.
type Asset struct {
	Kind      string         `json:"kind"`
	MediaType string         `json:"media_type,omitempty"`
	URL       string         `json:"url,omitempty"`
	Path      string         `json:"path,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

// Result is the output of [Extractor.Extract].
type Result struct {
	Title    string         `json:"title,omitempty"`
	Text     string         `json:"text"`
	Metadata map[string]any `json:"metadata,omitempty"`
	Entities []Entity       `json:"entities,omitempty"`
	Assets   []Asset        `json:"assets,omitempty"`
}

// Extractor turns content into text, metadata, entities and assets.
type Extractor interface {
	Extract(ctx context.Context, in Input) (Result, error)
}

// ExtractorFunc adapts a function to [Extractor].
type ExtractorFunc func(ctx context.Context, in Input) (Result, error)

// Extract implements [Extractor].
func (f ExtractorFunc) Extract(ctx context.Context, in Input) (Result, error) { return f(ctx, in) }

// Config wires the ports of the default extractor. Every field is optional.
type Config struct {
	// OCR recognizes text in images; nil means [DefaultOCR].
	OCR OCR
	// Vision, when set, analyzes images; its result goes to
	// Metadata["vision"]. Nil means no model-backed image analysis.
	Vision VisionAnalyzer
	// Link fetches non-video URLs; nil means [NewLocalLinkProvider] with
	// defaults. Combine a local and a model-backed or hosted backend with
	// [NewLinkProvider] to get a fallback.
	Link LinkProvider
	// HTTPClient is used for YouTube caption fetches; nil means a client with a
	// 20 second timeout.
	HTTPClient *http.Client
	// UserAgent is sent on YouTube caption fetches.
	UserAgent string
	// EntityRules configures entity extraction; nil means [DefaultEntityRules].
	EntityRules *EntityRules
}

// New returns the default [Extractor]. It dispatches on the input:
//
//   - URL only: YouTube links get the description and captions
//     ([ExtractYouTubeTranscript]); other video hosts and video files get
//     subtitles through yt-dlp ([ExtractVideoTranscript]); any other URL goes to
//     the configured [LinkProvider].
//   - Path: PDF files go to [ExtractPDF], everything else to
//     [ExtractLocalAttachment] (markdown with frontmatter, DOCX, images with OCR
//     and optional vision, text and code).
//   - Bytes: PDF goes to [ExtractPDF] and HTML to [ExtractArticle]; other
//     types are written to a temporary file and handled as a Path.
//
// Entities are extracted from the resulting title and text.
func New(cfg Config) Extractor {
	if cfg.OCR == nil {
		cfg.OCR = DefaultOCR()
	}
	if cfg.Link == nil {
		cfg.Link = NewLocalLinkProvider(LocalLinkConfig{})
	}
	rules := DefaultEntityRules()
	if cfg.EntityRules != nil {
		rules = *cfg.EntityRules
	}
	return &defaultExtractor{cfg: cfg, rules: rules}
}

type defaultExtractor struct {
	cfg   Config
	rules EntityRules
}

// ErrNoInput is returned when an [Input] has no Bytes, Path or URL.
var ErrNoInput = errors.New("extract: input has no bytes, path or url")

func (e *defaultExtractor) Extract(ctx context.Context, in Input) (Result, error) {
	var (
		out ExtractedContent
		err error
	)
	switch {
	case in.Bytes != nil:
		out, err = e.fromBytes(ctx, in)
	case strings.TrimSpace(in.Path) != "":
		out, err = e.fromPath(ctx, in.Path, in.MIME, in.Kind)
	case strings.TrimSpace(in.URL) != "":
		out, err = e.fromURL(ctx, strings.TrimSpace(in.URL))
	default:
		return Result{}, ErrNoInput
	}
	if err != nil {
		return Result{}, err
	}
	if out.Metadata == nil {
		out.Metadata = map[string]any{}
	}
	return Result{
		Title:    out.Title,
		Text:     out.Text,
		Metadata: out.Metadata,
		Entities: ExtractEntities(e.rules, out.Title, out.Text),
	}, nil
}

func (e *defaultExtractor) fromURL(ctx context.Context, rawURL string) (ExtractedContent, error) {
	switch {
	case IsYouTubeURL(rawURL):
		yt, err := ExtractYouTubeTranscript(ctx, e.cfg.HTTPClient, rawURL, e.cfg.UserAgent)
		if err != nil {
			return ExtractedContent{}, err
		}
		return ExtractedContent(yt), nil
	case IsVideoTranscriptCandidateURL(rawURL):
		return ExtractVideoTranscript(ctx, rawURL)
	}
	content, err := e.cfg.Link.Fetch(ctx, rawURL)
	if err != nil {
		return ExtractedContent{}, err
	}
	meta := map[string]any{}
	for k, v := range content.Metadata {
		meta[k] = v
	}
	meta["extractor"] = "link:" + e.cfg.Link.Backend()
	meta["final_url"] = content.FinalURL
	meta["summary"] = content.Summary
	meta["blocked"] = content.Blocked
	return ExtractedContent{Title: content.Title, Text: content.Text, Metadata: meta}, nil
}

func (e *defaultExtractor) fromPath(ctx context.Context, path, mimeType, kind string) (ExtractedContent, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".pdf" || baseMIME(mimeType) == "application/pdf" || kind == "pdf" {
		body, err := os.ReadFile(path)
		if err != nil {
			return ExtractedContent{}, fmt.Errorf("read pdf: %w", err)
		}
		return extractPDF(ctx, body)
	}
	if kind == "" && strings.HasPrefix(baseMIME(mimeType), "image/") {
		kind = "image"
	}
	out, err := ExtractLocalAttachment(ctx, path, mimeType, kind, e.cfg.OCR)
	if err != nil {
		return ExtractedContent{}, err
	}
	if e.cfg.Vision != nil && (kind == "image" || isImageExt(ext)) {
		analysis, verr := e.cfg.Vision.AnalyzeImage(ctx, path, visionContext(out))
		if verr != nil {
			out.Metadata["vision_error"] = verr.Error()
		} else {
			out.Metadata["vision"] = analysis
			out.Metadata["vision_backend"] = e.cfg.Vision.Backend()
		}
	}
	return out, nil
}

// visionContext is the deterministic metadata handed to a VisionAnalyzer.
func visionContext(out ExtractedContent) map[string]any {
	current := map[string]any{}
	for _, key := range []string{"image_format", "image_width", "image_height", "ocr_status"} {
		if v, ok := out.Metadata[key]; ok {
			current[key] = v
		}
	}
	if text := strings.TrimSpace(out.Text); text != "" {
		current["extracted_text_preview"] = previewExtractedText(text, 240)
	}
	return current
}

func (e *defaultExtractor) fromBytes(ctx context.Context, in Input) (ExtractedContent, error) {
	mt := baseMIME(in.MIME)
	switch {
	case mt == "application/pdf" || in.Kind == "pdf":
		return extractPDF(ctx, in.Bytes)
	case mt == "text/html" || mt == "application/xhtml+xml":
		return ExtractArticle(in.Bytes, in.URL)
	}
	ext := extensionFor(in)
	dir, err := os.MkdirTemp("", "extract-input-*")
	if err != nil {
		return ExtractedContent{}, fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "input"+ext)
	if err := os.WriteFile(path, in.Bytes, 0o600); err != nil {
		return ExtractedContent{}, fmt.Errorf("write temp input: %w", err)
	}
	return e.fromPath(ctx, path, in.MIME, in.Kind)
}

func extensionFor(in Input) string {
	if ext := filepath.Ext(in.Path); ext != "" {
		return strings.ToLower(ext)
	}
	switch baseMIME(in.MIME) {
	case "text/markdown", "text/x-markdown":
		return ".md"
	case "text/plain":
		return ".txt"
	case "application/json":
		return ".json"
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return ".docx"
	case "image/jpeg":
		return ".jpg"
	}
	if exts, err := mime.ExtensionsByType(baseMIME(in.MIME)); err == nil && len(exts) > 0 {
		return exts[0]
	}
	return ""
}

func baseMIME(raw string) string {
	return strings.ToLower(strings.TrimSpace(strings.Split(raw, ";")[0]))
}
