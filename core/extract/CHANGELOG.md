# Changelog

This module is versioned independently with `core/extract/vX.Y.Z` tags.

## Unreleased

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
