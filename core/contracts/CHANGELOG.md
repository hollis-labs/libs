# Changelog

This module is versioned independently with `core/contracts/vX.Y.Z` tags.

## Unreleased

## v0.1.0 — 2026-12-02

### Added

- `objects`: the object envelope (`Object`, `Correlation`, `Meta`) with its
  JSON Schema `object-1.json`, `ParseObject`, `Object.Validate`,
  `ValidateNamespace` and `NewID`.
- `objects`: the kind definition (`KindDef`, `Lifecycle`, `Decay`, `Index`,
  `EdgeSpec`, `CorrelationRule`) with its meta-schema `kind-1.json`,
  `ParseKindDef`, `KindDef.Validate` and the JCS SHA-256 definition hash
  (`KindDef.Hash`, `HashAlgorithm`).
- `objects`: `Compile` and `Compiled` to validate data and objects against a
  kind; `Registry`, an in-memory registry of code and runtime kinds that
  rejects conflicting redefinitions and resolves child kinds to parents.
- `objects`: `Kind[T]`, the generic Model helper tying a Go type to its kind.
- `tag`: the `tag` kind, version 1 (`tag-1.json`).
- `comment`: the `comment` kind, version 1 (`comment-1.json`), with an `on`
  edge to any kind and inverse `comments`.
