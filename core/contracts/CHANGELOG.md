# Changelog

This module is versioned independently with `core/contracts/vX.Y.Z` tags.

## Unreleased

## v0.5.0 — 2026-12-04

### Added

- `ref`: `Ref`, a `<scheme>:<rest>` pointer to a web page or to a thing in
  any system (the scheme set is open). `Parse` checks the shape: a scheme of
  at least two characters, a non-empty rest, no whitespace, control
  characters or backslashes, no credentials and a host on web refs; it
  refuses the schemes that carry code or content (`javascript`, `vbscript`,
  `data`, `about`, `blob`) and host-and-port input (`localhost:8080`,
  `example.com:8080/path`). `Normalize` (rules versioned as
  `NormalizationVersion` 1) lowercases the scheme and, for web refs, the
  host (IDNA ASCII form, trailing dot dropped, IPv6 kept in brackets), drops
  default ports, fragments (except single-page routes `#/...`, `#!...`) and
  tracking parameters (`TrackingParams`), normalizes percent-encoding and dot
  segments, reads ports as numbers (`0443` is the default), and sorts the
  query by key (repeated keys keep their order), split by hand so pairs that
  do not decode are kept. Ports over 65535, IPv6 zone ids and non-ASCII hosts
  that are not valid internationalized names are refused. Other refs keep their rest as is: `git:owner/repo` and an https
  URL of the same repository are different identities.
- `bookmark`: the `bookmark` kind, version 1: a target ref, title,
  description, summary, site, images (http(s) only), media type, notes (each
  with its time), related refs, a correlation, provenance, a count of
  distinct saves with their ids and times (and up to 1000 sorted digests of
  trimmed ones), and per-field stamps (`SetMerged` stamps a merged text so
  only a save strictly newer in time replaces it; save ids are at most 248
  bytes and may not contain `+merged`). Replays are recognized exactly for
  the newest 1200 saves; past that, a save dated older than every save kept
  is taken for a replay and not counted (`save_count` can undercount
  backdated saves of a bookmark saved more than 1200 times). Filter fields `target_ref`, `media_type`, `saved_by`,
  `save_count`; a `points_to` edge to any kind, inverse `bookmarked_by`.
  `ID` derives a stable object id from the kind, `ref.NormalizationVersion`,
  a namespace and the normalized target (with an optional seed; fields
  length-prefixed; an invalid target is an error). `Merge` applies a save
  (a save id and a time required): counted once per save id (a known save
  still applies its fields); every single value is the newest save's by
  time, then save id, so the order saves arrive in does not matter; notes
  and refs merged; text cut to the limits of the schema; a changed
  description or summary reported for the writer to merge. `DisplayTitle`
  falls back to the target.

## v0.4.0 — 2026-12-03

### Added

- `directive`: the directives/1 contract. It defines the Go types and an
  embedded JSON Schema (draft 2020-12, `schemas/directives-1.json`) for a
  directive parse `Result`, `Directive`, `Segment`, `Diagnostic`,
  `Position`/`Span` and the command `Registry` (`Command`, `ArgSchema`,
  `Arg`). It provides `ParseResult`, `ParseDirective`, `ParseSegment` and
  `ParseRegistry` (schema validation, then a strict decode), `Validate`
  methods, `ValidateJSON` for any single definition, and `Hash`, the
  JCS SHA-256 definition hash of the schema. The parser is
  `core/directives`.

## v0.3.0 — 2026-12-03

### Added

- `comment`, `document`, `forum` (post): version 2 of the `comment`,
  `document` and `post` kinds, identical to version 1 except that
  `index.embed` names `body`, so search embeds it. Same data schema and
  lifecycle, so objects move between the versions freely.
- `comment.DefinitionV1`/`KindV1`/`VersionV1`, the same for `document`, and
  `forum.PostDefinitionV1`/`PostKindV1`/`PostVersionV1`: version 1, still
  exported for stores that hold objects written with it.

### Changed

- `comment.Definition`/`Kind`/`Version`, `document.Definition`/`Kind`/
  `Version` and `forum.PostDefinition`/`PostKind`/`PostVersion` now name
  version 2. Register version 1 beside it where objects of version 1 exist.

### Unchanged

- The version 1 definitions and their golden hashes.

## v0.2.0 — 2026-12-02

### Added

- `objects`: `EdgeSpec.Schema`, an optional JSON Schema (draft 2020-12) for
  an edge's data, held to the rules of a kind's data schema (an object schema,
  closed throughout). The meta-schema `kind-1.json` accepts it; it is optional,
  so existing definitions and their hashes are unchanged.
- `objects`: `Compiled.ValidateEdgeData`. An edge without a schema takes no
  data; on an edge with one, absent data is checked as `{}`.
- `objects`: `Meta.TombstonedBy` (`tombstoned_by`), the principal that
  tombstoned the object, in the envelope schema `object-1.json` as an optional
  property; it requires `tombstoned_at`.
- `collection`: the `collection` kind, version 1 (mutable), with an ordered
  `contains` edge to any kind (inverse `collections`) whose data is an optional
  note.
- `forum`: the `forum` and `thread` kinds (mutable) and the `post` kind
  (revisioned), version 1. `forum —has→ thread` (unordered, inverse `forum`),
  `thread —has→ post` (ordered, inverse `thread`), `post —reply_to→ post`
  (inverse `replies`).
- `document`: the `document` kind, version 1 (revisioned): title, summary,
  body, format, doc_type, source, source_uri, with a `supersedes` edge to a
  document (inverse `superseded_by`).
- `attachment`: the `attachment` kind, version 1 (append-only): a blob
  reference (uri, media_type, size, sha256, name, description), no bytes, with
  an `attached_to` edge to any kind (inverse `attachments`).
- `inbox`: the `inbox-item` kind, version 1 (revisioned): status (new,
  accepted, rejected, archived), reasons, reviewer, note, decided_at, with a
  `subject` edge to any kind (inverse `inbox_items`); `CanTransition` and
  `Item.Decide`.

### Unchanged

- `tag/1` and `comment/1` definitions and hashes.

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
