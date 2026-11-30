# core/extract

`github.com/hollis-labs/libs/core/extract` turns bytes, files and URLs into
text, metadata, entities and assets behind one interface:

```go
x := extract.New(extract.Config{
	OCR:    extract.TesseractOCR{},             // optional; DefaultOCR otherwise
	Vision: myVisionAnalyzer,                   // optional model-backed port
	Link:   extract.NewLinkProvider(extract.NewLocalLinkProvider(extract.LocalLinkConfig{}), myFallback),
})
res, err := x.Extract(ctx, extract.Input{URL: "https://example.com/post"})
```

The module carries no model or hosted-service client: vision analysis, the
link-fetch fallback and OCR are ports the application wires. See the package
documentation for the formats covered.

## Dependencies

| Module | Why |
|---|---|
| `github.com/mackee/go-readability` | Article extraction from HTML (pulls `golang.org/x/net/html`). |
| `github.com/ledongthuc/pdf` | Embedded PDF text without an external program. |
| `gopkg.in/yaml.v3` | Markdown frontmatter. |

Optional external programs: `tesseract`, `pdftotext`, `ocrmypdf`, `yt-dlp`,
and `swift` on macOS.
