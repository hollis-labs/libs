# core/contracts

Look in libs/core/contracts/<spec> for types and validation that producers and consumers must agree on. Keep app-private types with the app.

One module (`github.com/hollis-labs/libs/core/contracts`), one ordinary Go
package per spec. Specs hold types, embedded JSON Schemas and validation. They
hold no storage and no service.

| Package | Spec |
|---|---|
| `objects` | The object envelope, the kind definition and its meta-schema, edge specs, the definition hash, an in-memory kind registry, and the `Kind[T]` Model helper. |
| `tag` | The `tag` kind, version 1. |
| `comment` | The `comment` kind, version 2 (body embedded; version 1 still exported), with an `on` edge to any kind. |
| `collection` | The `collection` kind, version 1, with an ordered `contains` edge to any kind. |
| `forum` | The `forum` and `thread` kinds, version 1, and `post`, version 2 (body embedded; version 1 still exported): `forum —has→ thread —has(ordered)→ post`, `post —reply_to→ post`. |
| `document` | The `document` kind, version 2 (body embedded; version 1 still exported), with a `supersedes` edge to a document. |
| `attachment` | The `attachment` kind, version 1: a blob reference, with an `attached_to` edge to any kind. |
| `inbox` | The `inbox-item` kind, version 1: review status, with a `subject` edge to any kind. |
| `bookmark` | The `bookmark` kind, version 1: a pointer to a ref with what is known about it, notes, a save count and per-field stamps (order-independent merge), with a `points_to` edge to any kind (read back as `bookmarked_by`); `ID` for one bookmark per target and `Merge` for re-saves. |
| `ref` | Refs (not a kind): a `<scheme>:<rest>` pointer to a web page or a thing in any system, with parsing and normalization (web refs lose tracking parameters, fragments and default ports). |
| `directive` | The directives/1 contract (not a kind): a directive parse result (directives, segments, diagnostics) and the command registry, as Go types and one JSON Schema document with a definition per part. |

## Kinds

Every shared primitive is a *kind*, identified by `name` and an integer
`version`. A kind definition declares:

- `schema`: a JSON Schema (draft 2020-12) for the object's `data`. Every object
  schema in it must be closed (`additionalProperties: false`, a typed
  `additionalProperties` schema, or `unevaluatedProperties: false`), so unknown
  properties are rejected. There is no free-form extension bag.
- `parent` and `cardinality`: set only on a *child kind*, which attaches typed
  data to an object of the parent kind.
- `lifecycle`: `mutability` (`mutable`, `revisioned`, `append_only`),
  `retention` (`keep` or `ttl:<duration>`) and an optional `decay`
  (`half_life`, `floor`); decay is off when absent.
- `index`: `filter`, weighted `fulltext` and `embed` fields. Fields that are
  not named are never indexed. Each field must be a property in `schema`.
- `edges`: allowed outgoing edges, each with `name`, `targets` (kind names or
  `*`), `cardinality`, an optional `inverse`, `ordered` and an optional
  `schema` for the edge's data, held to the same rules as the kind's `schema`.
  An edge without a `schema` carries no data (`Compiled.ValidateEdgeData`).

  An edge spec is declared on its source kind. An edge that any kind may hold
  toward a kind ("`* —attachment→ attachment`") is declared the other way
  round, on that kind toward `*`, and read from the other end by its inverse:
  `comment —on→ *` (read as `comments`), `attachment —attached_to→ *`
  (`attachments`), `inbox-item —subject→ *` (`inbox_items`). Existing kinds
  need no new version to gain it.
- `correlation`: the correlation IDs an object of the kind must carry
  (`required`) or may carry (`allowed`). Any other correlation ID is rejected.

Definitions are validated against the embedded meta-schema
(`objects/schemas/kind-1.json`) and then semantically (the schema compiles and
is closed, index fields exist, edges are well formed). The definition hash is
the lowercase hex SHA-256 of the RFC 8785 (JCS) form of the definition
(`objects.HashAlgorithm`). An object records it as `schema_hash`.

A new version of a kind must accept old data or ship an upcaster. A breaking
change needs a new version; old versions stay registered while objects still
use them. A version, once published, never changes: changing its definition
changes its hash, and a registry rejects a second definition for the same
name and version.

## Objects

The envelope (`objects/schemas/object-1.json`) carries `id` (ULID), `kind`,
`kind_version`, `schema_hash`, a scope-rooted `namespace` (`project/<id>/...`,
`user/<id>/...`, `app/<id>/...`, `org/<id>/...`, `session/<id>/...`,
`system/...`), typed `correlation`, the kind's `data`, system-owned `meta` and
`tags` (tag object IDs). Edges are stored outside the envelope. A tombstoned
object carries `meta.tombstoned_at` and `meta.tombstoned_by`.

## Use

```go
// Code kinds: a Go type tied to its definition.
c, err := comment.Parse(raw)        // strict: schema plus unknown-field rejection
obj, err := comment.Kind.Encode(obj, c)

// Runtime kinds and code kinds side by side.
reg := objects.NewRegistry()
_, err = reg.Register(tag.Definition(), objects.SourceCode)
_, err = reg.Register(def, objects.SourceRuntime)
err = reg.ValidateObject(obj)
```

Consumers must bound request sizes before parsing.
