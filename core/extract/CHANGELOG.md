# Changelog

This module is versioned independently with `core/extract/vX.Y.Z` tags.

## Unreleased

## v0.1.1 — 2026-12-01

### Security

- `AppleVisionOCR` passes an absolute image path, as `TesseractOCR` does, so a leading `-` is
  never an option.

## v0.1.0 — 2026-12-01

### Security

- yt-dlp calls pass the URL after `--`, and `ExtractVideoTranscript`, the
  yt-dlp fallback and `IsVideoTranscriptCandidateURL` accept only absolute
  http(s) URLs with a host (argument injection fix).
- `TesseractOCR` passes an absolute image path so a leading `-` is never an
  option.
- YouTube response reads are capped at 16 MiB; DOCX zip entries at 32 MiB.

### Changed

- PDF extraction through the dispatcher uses the caller's context for
  pdftotext and ocrmypdf timeouts.

### Added

- `Extractor`, `Input`, `Result`, `Entity`, `Asset` and `New`: one extraction
  interface with a default dispatcher over bytes, paths and URLs.
- Format extractors ported from the Fragments Engine (source commit 48a2235):
  `ExtractArticle` (readability), `ExtractPDF` (embedded text, pdftotext,
  ocrmypdf), `ExtractLocalAttachment` (DOCX, markdown frontmatter, text, code,
  images), `ExtractYouTubeTranscript`, `ExtractVideoTranscript`.
- Ports: `OCR` (`TesseractOCR`, `AppleVisionOCR`, `OCRChain`, `DefaultOCR`),
  `VisionAnalyzer` (`NewVisionAnalyzer` with confidence fallback) and
  `LinkProvider` (`NewLocalLinkProvider`, `NewLinkProvider` with fallback).
- `ExtractEntities`, `EntityRules`, `SharedByKind`: model and tool entities
  from text, with the tool list supplied by the application.
- HTML helpers `ParseMetaTags`, `HTMLTitle`, `NormalizeText`, `PreviewText`.
