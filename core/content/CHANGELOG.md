# Changelog

This module is versioned independently with `core/content/vX.Y.Z` tags.

## Unreleased

## v0.1.0 — 2026-12-01

### Added

- `Item`, `Source`, `Provenance`, `Facet`, `Revision`, `AttachmentRef`,
  `AdapterVersion`: the generic content envelope, with `Item.Validate`.
- Media vocabulary ported from the Fragments Engine (source commit 48a2235):
  `MediaKind`, `AttachmentRole`, `ContentDigest`, `DigestBytes`, `DigestText`,
  `StableMediaAssetID`, `StableAssetVariantID`.
- `capture`: the capture v1 wire contract, moved over as written from the
  Fragments Engine (`contracts/browser-capture-reader/v1` at 48a2235): JSON
  Schemas, OpenAPI document, manifest and fixtures embedded unchanged; Go
  types for the capture-side documents and strict decoders. Reader documents
  are schema files only.
