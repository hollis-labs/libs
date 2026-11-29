# agent/pipeline

Versioned shared types and pure functions for shadow agent-output decisions,
log-only feedback, resolved context tool policies and replayed configuration
candidates. The library owns no store, HTTP client/server, classifier, agent,
activation path or delivery side effect. Its only module dependency is
`agent/desk` v0.1.0 for the established delivery-policy shape.

```sh
go get github.com/hollis-labs/libs/agent/pipeline@v0.1.0
```

## Policy construction and validation

Build a `ContextSnapshot`, set its ID with `SnapshotID(snapshot)`, and include it
in a `PolicyBundle`. There must be exactly one non-expiring default scope; seat
and session overrides are optional. Set `bundle.Digest = Digest(bundle)` before
calling `bundle.Validate()`. `Decode(data, &bundle)` rejects unknown, duplicate,
incorrectly cased, missing and null required fields; call `Validate()` afterwards
for semantic checks, including digest verification. Hosts must bound request
bytes before decoding. Error values are `*pipeline.Error`, with `StatusCode()`
for transport adapters.

`CheckReplacement(current, next, adoptWriter)` validates ordering and writer
ownership without changing anything. The host must persist a successful
replacement transactionally before swapping its immutable in-memory snapshot
and appending `policy.applied`. `replayed == true` means no second event. An
explicit writer takeover still needs a revision above the applied revision.

`ResolveScope(bundle, seat, session, now)` chooses unexpired session, then seat,
then default. Its result shares immutable bundle data. Copy before modifying it.
`ToolsRestricted` is never inferred from list length: true plus an empty list
allows only mandatory floor tools. Names are exact, with no `*`, `?` or `[`.
`ContextSnapshot.AllowsTool(name, hostFloor)` unions `SafetyFloor()` with the
host's additional floor. `SafetyFloor()` returns a fresh slice so callers cannot
mutate the mandatory set.

`Tighter(saved, applied)` implements the admission comparison: restricted vs
unrestricted, or a strict subset when both are restricted. It compares sets,
ignoring floor entries as a separate enforcement layer. Equal and incomparable
lists return false. Waiting for acknowledgement and refusing a turn are the
host's responsibilities; this function performs no waiting.

## Wire names and identities

All JSON fields use the contract's snake_case names. Main schemas are
`pipeline.decision/1`, `pipeline.decisions/1`, `pipeline.event/1`,
`pipeline.feedback/1`, `pipeline.policy/1`, `pipeline.policy.ack/1`,
`pipeline.policy.sync/1`, `pipeline.effective/1`, `pipeline.denial/1`,
`pipeline.candidate/1`, `pipeline.replay/1`, `pipeline.approval/1` and
`pipeline.error/1`. `Decisions` is the page response; `DecisionSummary` flattens
one decision with feedback metadata; `DecisionDetail` joins immutable decisions
with append-only feedback and candidate IDs.

`DecisionID(seat, session, conversationID, runID, subject)` hashes the literal
pipe-delimited six-field subject key, then takes the first 26 lowercase base32
characters, prefixed `dec_`. Identifiers must not contain `|`; validators reject
that ambiguity. A recovered observation without its published run ID uses an
empty run-ID component and records `source_run_id`. Hosts insert by stable ID
and emit an event only for the first insertion.

An `Event` has exactly one payload selected by `type`: `hello`, `decision`,
`feedback`, `policy` (an `Ack`), `denial`, or `gap`. A retention gap instead uses
`from`, `to`, `reason: "retention"`. The envelope is always
`schema: "pipeline.event/1"`; SSE's event name is `pipeline.event` and its ID is
`seq`. The hello frame does not advance the client's replay cursor. A decision
list's `head` and rows must come from the same read transaction; subscribe after
that head. Deduplicate decisions/feedback by their IDs, not by stream sequence.

## Canonical form and hashes

`Canonical(value)` is compact JSON with lexicographically sorted object keys,
HTML escaping disabled, and array order preserved. Integer values do not pass
through floating point; large uint64 revisions stay exact. Numbers keep the
representation produced by Go's JSON encoder, or the lexical form of an input
`json.Number`. This format is deliberately specified here; it is **not RFC
8785**. Wire consumers should use the shared Go functions for authoritative
hashing. A browser must not recompute uint64 revisions through JavaScript floats.

`Digest(value)` returns `sha256:` followed by lowercase hex. Its typed rules are:

- `PolicyBundle`: omit only top-level `digest` and `created_at`. Revision and
  writer remain bound. Arrays are ordered, including rules and provenance.
- `ContextSnapshot`: omit `id`. `SnapshotID` uses the first 16 hex digits with
  the `ctx_` prefix. The explicit restriction flag is part of the hash.
- `Candidate`: hash only `{base, ops}`. `CandidateDigest(base, ops)` produces
  exactly the same target, independent of candidate ID, state or comment.
- `ReplayReport`: omit top-level `digest`, recursively omit identifier fields
  (`id`, `*_id`) and timestamps (`at`, `*_at`), and sort omissions, transitions
  and samples by their non-identity content. The remaining metrics and input
  digests are bound. Hashes do not depend on replay-row IDs or insertion order.
- Other values: hash their complete canonical representation.

Passing a JSON map to `Digest` hashes the complete map: typed exclusions require
one of the types above. Tool lists should be sorted/deduplicated by the policy
producer when its inputs are sets; the library does not reorder policy arrays.
`testdata/vectors.json` records normative identity, snapshot, candidate and
post-patch hashes for interoperability.

## Closed patches and replay

`PatchOp` accepts exactly these payloads. All other payload fields are rejected:

| op | Fields |
|---|---|
| `add_owner_rule` | `index`, `rule` (`ClassRule`) |
| `update_owner_rule` | `rule_id`, `rule` (same ID) |
| `remove_owner_rule` | `rule_id` |
| `set_facet` | `facet` (`kind` or `urgency`), `policy` (`FacetPolicy`) |
| `add_delivery_rule` | `index`, `delivery_rule` (`desk.Rule`) |
| `remove_delivery_rule` | `name` (owner delivery rule name) |

Indices are zero-based insertion positions, including append at the list length.
The ops array is ordered. Unknown/missing targets and duplicate rule identities
are errors. Only off/shadow gates are accepted. Contexts, pins, tool lists,
floors, activation modes and safety invariants cannot be patch targets.

`ApplyPatch(bundle, ops)` validates and deep-copies inputs, applies only those
operations, revalidates, and recomputes the result's digest. It retains the base
revision and creation time. The host compares this digest to the immutable
approval's `after_digest`, then increments the persisted bundle revision and
re-digests inside its own apply transaction. `ApplyPatch` never approves, applies
live policy, trains a classifier or emits an event. Those authority and
transaction boundaries belong to the host.

## Schema and TypeScript generation

The complete JSON Schema document is `schema/pipeline.json` (draft 2020-12),
with named wire types under `$defs`. Use a `$ref` to the desired type. Structural
constraints, tagged unions and enums are represented there; semantic hashes,
set comparison, provenance and cross-record invariants require Go validators.
The TypeScript generator reads that same in-memory schema and prints declarations.
Nil Go arrays/maps are nullable in TypeScript; clients can use `value ?? []`.

```sh
# In a consuming application; stdout is the generated artifact.
go run github.com/hollis-labs/libs/agent/pipeline/cmd/pipeline-schema@v0.1.0 -format typescript > pipeline.gen.ts

# In this module when changing the contract:
go run ./cmd/pipeline-schema -format json > schema/pipeline.json
go run ./cmd/pipeline-schema -format typescript > /tmp/pipeline.gen.ts
```

Review/regenerate consumer artifacts when adopting a release. The library does
not install a mutable-file equality assertion in a consumer's test suite.

## Conformance

Adapt a consumer's isolated implementation to `pipelinetest.Backend`, then call
`pipelinetest.Run(t, factory)`. The suite exercises replacement ordering and
atomic rejection, writer adoption, decision deduplication, log-only feedback
idempotency, list-head resume, replay overlap and retention-gap recovery. Each
factory invocation needs a fresh disposable backend and must register cleanup.
`pipelinetest.Bundle`, `Decision`, `Seal` and `Now` supply validated fixtures.

The suite does not simulate a running agent, enforce tools, prove process
restart durability, or review a UI. Consumers must separately test live-stream
terminal ordering, tool execution, recovery and their actual storage boundary.

```sh
go test -race ./...
go vet ./...
```
