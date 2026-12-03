# Changelog

This module is versioned independently with `core/directives/vX.Y.Z` tags.

## Unreleased

## v0.1.0 — 2026-12-03

### Added

- `Parse(Input, Options) Result`: the directives/1 parser. The input is
  plain text or a sequence of turns. It finds `::command [args] [prompt]`
  lines outside fenced code, indented code and blockquotes (`\::` escapes a
  line), and reads nothing else in the text.
- Segments: `topic` (alias `new-topic`), `context_start`/`context_end`,
  `zoom`/`zoom_out`, nested and allowed to cross turns. An implicit segment
  holds document-level `config`. `config` cascades.
- Scope resolution for actions: the innermost open segment, or else the
  text since the previous action or segment boundary. The parser records
  spans and does not interpret the prompt.
- Confidence in [0,1] with reasons. `accepted`/`review` buckets use
  configurable thresholds; dropped candidates are reported as diagnostics.
  Unbalanced markers and other malformed input become warnings.
- `Registry`: commands with aliases, category, structure role, arg schema
  (types, required, enum), description and `maps_to`. `DefaultRegistry`,
  `Merge`, `Validate`, `ParseRegistryJSON` (strict) and `ParseRegistryYAML`
  (a YAML subset, standard library only).
- Line tags (`#tag`, `+tag`) taken from the directive's prompt, which can be
  switched off.
- `Hash`: the idempotency hash over command, sorted args, prompt and the
  SHA-256 of the scope text.
- 67 shared test vectors in `testdata/vectors`, with the file format
  documented for other implementations. Fuzz tests for `Parse` and the YAML
  reader.
- `docs/reading-guide.md`: instructions for agents that read directives,
  written to be pasted into a system prompt.

### Notes

- The Go types match the directives/1 contract in `core/contracts/directive`
  field for field and in JSON shape, but are declared here: that package is
  not released yet, and this module cannot depend on an unreleased version.
  Once it is released, these types can become aliases of the contract types
  without breaking callers.
- Replaces `ui/ui-go/directives`, which is now deprecated.
