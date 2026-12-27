# Changelog

## Unreleased

- Steering, the mid-turn input extension (`steering.go`): an Agent that
  implements `Steerer` is advertised at the top level of the initialize
  result as `_meta.steering.supported`, and `Server` serves
  `_session/steering` for it. An unknown session is `-32002`, an empty
  prompt `-32602`, and a session with no running turn is answered
  `promptRequired` without calling the agent. `ClientConn.Steer` sends it.
  A steer is bound to the turn running when it arrives (admitted in wire
  order with prompts and cancels): `Steerer.Steer` gets that `Turn`, a
  context that ends with it, and must give the input to that turn only;
  `Agent.Prompt` finds its own with `TurnOf(ctx)`. A steer whose turn ended
  first is answered `promptRequired` and never reaches a later turn.
  Turns are unique in the process, across a session's close and resume,
  load, and connections.
- `ServerOptions.InitializeMeta` and `Server.InitializeMeta`: the initialize
  result's top-level `_meta`.

## v0.1.0

- First version: ACP in both roles over one set of wire types.
  - Wire types for v1 (initialize, authenticate, session
    new/load/resume/list/close, prompt, cancel, set_mode,
    set_config_option, session/update, request_permission) with `_meta` as
    raw JSON. Unknown fields and update kinds round-trip unchanged.
  - v2-ready resume: `ResumeSessionRequest.ReplayFrom`, the `replay_complete`
    update, and refusal of unserved cursor types with `-32602`.
  - `Transport` with `NewStdioTransport` (newline-delimited, bounded by
    `MaxFrameBytes`) and `StartProcess`. A frame-level seam for WebSocket.
  - `Conn`: symmetric JSON-RPC 2.0 with ordered notifications, concurrent
    requests, `Send`/`Wait`, and a wire-order frame `Observe` hook.
  - `Server` and `Session`: the agent side, with capabilities derived from
    optional interfaces, one turn per session, cancel to `cancelled`,
    permission requests, update emitters and the extension hook.
  - `ClientConn`: the client side.
  - `acptest`: `RunClientConformance` (the libs client role plus the
    chatstream ACP decoder over a stdio tap), `EchoAgent` and `Main`.
  - `acprunner`: an `agent/chat` runner over ACP that passes
    `chattest.RunnerConformance` and resumes sessions after an agent restart.
  - Fuzz targets `FuzzDecodeFrame` and `FuzzServeFrame` for inbound frames.
  - Review fixes (#190): `title` on `tool_call`/`tool_call_update` decodes into
    `ToolCall.Title` and is always written on `tool_call`; MCP servers with
    `"type":"stdio"` are accepted and keep their type; replay on resume is
    gated on v2 or `MetaResumeReplay` (`ServerOptions.ResumeReplay`,
    `AgentCapabilities.ReplayOnResume`, `ErrReplayUnsupported`); a prompt
    during a turn is held and run in wire order instead of refused with
    `-32600`; `ErrUnknownSession` carries `data.sessionId`;
    `Implementation.version` is always written.
  - Review fixes (#191): conformance step 3 requires `cancelled` exactly;
    step 6 (`ResumeWithSessionResume`) asserts on the raw frames, requires
    exactly one `replay_complete` when replay is in play, and requires no
    replay from a v1 agent that does not advertise it (`EchoV1Target`).
