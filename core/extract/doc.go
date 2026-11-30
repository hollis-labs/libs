// Package extract turns content into text, metadata, entities and assets.
//
// There is one interface, [Extractor]:
//
//	Extract(ctx, Input{Bytes | Path | URL, MIME}) -> Result{Text, Metadata, Entities, Assets}
//
// [New] returns the default implementation, which dispatches to the
// format-specific extractors that can also be called directly:
//
//   - HTML: readability article extraction ([ExtractArticle]).
//   - PDF: embedded text, then pdftotext, then ocrmypdf ([ExtractPDF]).
//   - DOCX, markdown with YAML frontmatter, text and code, images
//     ([ExtractLocalAttachment]).
//   - YouTube description and captions, with yt-dlp as fallback
//     ([ExtractYouTubeTranscript]); other video hosts through yt-dlp
//     ([ExtractVideoTranscript]).
//   - Any other URL through a [LinkProvider], with an optional fallback
//     backend ([NewLinkProvider]).
//
// # Ports
//
// The package holds no model or hosted-service client. Everything that needs
// one is a port the application wires:
//
//   - [OCR]: image text recognition. [TesseractOCR] shells out to the
//     tesseract program; [AppleVisionOCR] uses macOS Vision; [DefaultOCR]
//     chains them.
//   - [VisionAnalyzer]: model-backed image analysis, with
//     [NewVisionAnalyzer] adding a confidence-based fallback.
//   - [LinkProvider]: URL fetching. [NewLocalLinkProvider] fetches directly;
//     a model-backed or hosted fallback is another LinkProvider.
//
// The local link fetcher ([NewLocalLinkProvider]) fetches any URL it is given,
// so SSRF protection (blocking private and loopback addresses) is the
// caller's job.
//
// External programs (tesseract, pdftotext, ocrmypdf, yt-dlp, swift) are
// optional: when one is missing the extractor falls back or reports it in the
// result metadata.
package extract
