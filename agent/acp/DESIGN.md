# agent/acp design

Why this module exists, what it covers, and why it hand-rolls JSON-RPC
instead of building on `github.com/coder/acp-go-sdk`.

## Scope

One ACP package that both roles use:

- wire types for every v1 method and `session/update` kind this package serves;
- a frame `Transport`, with stdio now and room for WebSocket later;
- a symmetric JSON-RPC `Conn`;
- the agent side (`Server`): initialize and capabilities, session
  new/load/resume/list/close, prompt, cancel, `session/update` emitters,
  permission requests, modes, config options and the extension hook;
- the client side (`ClientConn`);
- `acptest`: a fake agent, a stdio tap and the client conformance harness;
- `acprunner`: an `agent/chat` runner over ACP.

Out of scope: multi-client fan-out (the relay or seat host does it), the
remote transport (a Draft RFD), and the T1 extensions (a later task, which
plugs into `ServerOptions.CapabilityMeta` and `ExtensionHandler`).

## Protocol version

- **v1 is what is served.** `initialize` answers `protocolVersion: 1`.
- **v2-ready means the resume path.** v2 (Preview, 2026-11-20) removes
  `session/load` and the client fs/terminal methods. It makes
  `session/resume` + `replayFrom` the only way back into a session.
  `replayFrom` is a tagged union whose one defined variant is
  `{"type":"start"}`. History is replayed before the response and ends with
  exactly one `replay_complete` update.
- **What this module carries now.**
  - `ResumeSessionRequest.ReplayFrom`. Unknown variants are kept whole in
    `ReplayFrom.Raw`.
  - `Server` refuses a cursor type it does not serve with `-32602`, as v2
    requires, and sends `replay_complete` after the agent's replay. An agent
    on `SessionResumer` is therefore already written the v2 way.
  - `SessionLoader` stays optional. A v2 server will stop advertising it.
- **The client advertises no fs or terminal capability.** v2 drops them.
- **Not done.** v2's `initialize` shape, the `capabilities.session` object,
  `state_update`, the error for an unsupported version (`-32022`), and the
  merged tool_call upsert. Each is a contained change when v2 leaves Preview.

## Transport seam

`Transport` moves whole frames: `ReadFrame`, `WriteFrame`, `Close`. Stdio adds
and strips the newline. A WebSocket transport maps one frame to one text
message. `Conn`, `Server` and `ClientConn` see only frames, so adding a
transport touches nothing else. `ConnOptions.Observe` sees every frame as it
is on the wire, in order, before dispatch or write. The chatstream decoder and
the conformance tap rely on it.

## Relation to the existing client (harness/core/adapters/acp)

The existing client role lives in `harness/core` (rank 4). This module lives
in `agent` (rank 5). Dependencies run one way, so the harness client cannot
import these types. Moving it here would break every importer, including the
five adapters and the wrapper, and would invert the group order.

It is aligned instead, with no change to `harness/core`:

- `acptest` alignment tests pin the two sets of types to one wire shape:
  - mcpServers, rendered by `hacp.SessionMCPServers` and here;
  - initialize capabilities, read by `hacp.ParseInitializeResult`;
  - the permission request and answer.
- The conformance harness drives agents built here with the harness client
  itself.

If the owners want literally shared types, the shared part has to move down,
to a module at rank 4 or below (for example `harness/acp` or `core/acp`), and
the harness client then imports it. That is the package-name question below,
not something this module decides.

## SDK choice: hand-rolled, not coder/acp-go-sdk

`github.com/coder/acp-go-sdk` v0.20.0 was evaluated (Apache-2.0, community,
pre-1.0, Go 1.21, no third-party dependencies, about 26k lines, mostly
generated from ACP schema 1.32.0).

| Criterion | coder/acp-go-sdk v0.20.0 | Hand-rolled (this module) |
| --- | --- | --- |
| Both roles | Yes: `AgentSideConnection`, `ClientSideConnection`. | Yes: `Server`, `ClientConn`, over one `Conn`. |
| Schema coverage | Full v1 schema 1.32.0, unstable methods included. | The subset both roles use. Unknown fields and update kinds round-trip raw. |
| v2 / `replayFrom` | No. `ProtocolVersionNumber = 1`; no `replayFrom` or `replay_complete` in v0.20.0. | `replayFrom` and `replay_complete` on `session/resume`, with cursor checks. |
| Agent API | One `Agent` interface with about a dozen required methods (Logout, DeleteSession, ResumeSession, ListSessions...). A method added upstream breaks every implementer. | A two-method `Agent` and optional interfaces. Capabilities are derived from what is implemented. |
| Turn semantics | Left to the agent: it must track cancellation and answer `cancelled` itself. | `Server` runs one turn per session, cancels its context on `session/cancel`, and always answers `cancelled`. |
| Churn | Pre-1.0. v0.20.0 "makes every planned API break at once" (MIGRATION_v0.20.md: `_meta`, raw JSON, `Patch[T]` fields, integer widths). | Changes when we choose to change it. |
| Transport seam | `io.Writer`/`io.Reader` byte streams. A WebSocket needs a stream adapter. | A frame-level `Transport`: one message per frame. |
| Raw frames | Not exposed. There is only an slog logger. | `ConnOptions.Observe`. The chatstream ACP decoder works on raw frames, so this is needed. |
| `_meta` / extensions | Good: `Meta` as raw JSON; `_`-prefixed methods through `ExtensionMethodHandler`. | The same model: `Meta` as raw JSON per key, `ExtensionHandler`, `Session.Call/Notify`, capability `_meta`. |
| Dependencies / licence | None / Apache-2.0. Fine for this public MIT repo. | Standard library only (the core package). |
| Fit with the harness client | None. The harness client is hand-rolled and cannot import an `agent` module either way. | Same JSON shapes, pinned by tests. |

**Decision: hand-rolled.** Three reasons decide it.

1. **v2.** The SDK has no v2 resume yet, and v2-readiness is a requirement.
2. **The turn contract.** The framework, not each agent, should own
   cancellation and the one-turn-per-session rule, and the SDK leaves both to
   the agent.
3. **Raw frames and a frame transport.** The chatstream decoder needs raw
   frames, and the remote transport needs a frame-level seam. The SDK offers
   neither.

Pre-1.0 churn makes its types a risk to export through Nanite's public
surface. The surface we need (about fifteen methods) is small enough to own.

What we keep from it:

- Field names and JSON shapes follow the same schema.
- `Meta` is raw JSON per key, as in the SDK since v0.20.
- Extension methods use the same `_` prefix rule.

**Revisit when** the SDK reaches 1.0 with v2 support and a frame-level hook. A
JSON parity test against its types would then be a cheap way to check this
module's shapes. It was not added now, to keep a pre-1.0 third-party module
out of this module's graph.

## Open questions for the libs owner

1. **Name and place.** `agent/acp` is a working name. If the harness client
   should share the types rather than be aligned with them, the types belong
   at rank 4 or below (see above).
2. **Module weight.** `acptest` imports `harness/core` (for the client role it
   drives) and `ui/ui-go` (for the decoder). Both are in this module's
   `go.mod`, although the core `acp` package uses only the standard library. A
   separate `agent/acp-conformance` module would keep them out, at the cost of
   one more tag.
