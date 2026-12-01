# Changelog

Changes to the independently versioned `core/launchspec` module.
The earlier package history remains in Git; its old version headings do not
represent releases of this module.

## Unreleased

## [0.1.0] - 2026-12-01

- Extract the launch contracts from `llm/core/contracts` at libs commit
  `ace7c37586dcc1b57506f9e53f20c6fd8342e4a5`, preserving history and tests.
- Name the root package `launchspec`; retain `capabilities` and `runtimes` as
  subpackages. Keep Go 1.26.9 and standard-library-only dependencies.
- Preserve wire tags, schema identifier, validation, profile resolution and
  overlay semantics, enum vocabularies, and opaque digest representation.
- Document destination-first publication and subsequent consumer migration and
  source removal. No consumer imports or dependency pins change in this stage.
- Add behavioral regression coverage for wire/digest bytes, zero/unset/clear
  overlays and profile resolution errors.
