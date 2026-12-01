# Changelog

## v0.4.1

- Send now: a run's terminal event waits (up to 30 s) for a message being handed to it, so
  `chat.steer` is always published in the run, before its end, also when the runner's turn ends
  as soon as it takes the message. Before, such a message was taken but missing from the stream.
  A run whose end is next takes no new steer: the text becomes an ordinary turn.

## v0.4.0

- Send now: `POST /conversations/{id}/turns` takes `delivery: "now"` and
  `Service.SteerAs` hands the owner's message to the active run without
  stopping it, through the new optional `chat.Steerer` on a `Run`. The run
  carries a `chat.steer` activity with the text; the receipt names that run.
  With no active run, or when the runner says its turn has just ended, the text
  becomes an ordinary turn. `Info.Steer` and `capabilities.steer` say whether a
  conversation offers it (never with an `Intercept`). New error
  `ErrSteerUnsupported` (`409 steer_unsupported`).
- An observed run's `run.start` carries `meta.origin: "runner"` and the turn's
  meta keys, so a run the runner started with no user message is marked.
- `Service.Notify` publishes a host's own conversation-level activity (a kind
  not under `chat.`), for example an agent's background work.

## v0.3.1

- `History` of a conversation with no runs answers `"events": []`, not `null`.

## v0.3.0

- Add `Service.Compact` and the optional `Compactor` Log extension (implemented
  by `sqlitestore`): delete finished runs' `part.delta` events, and any
  activity kinds the host names, without changing what a client draws
  (`part.end` carries each part's whole content; History and the stream already
  leave those deltas out). The run still going is left whole; the cursor space
  keeps its holes.

## v0.2.0

- Add `Service.History` and `GET /conversations/{id}/history`: a window of
  whole runs (newest last, finished runs without deltas) so a client draws the
  recent part of a long conversation at once and reads older windows on
  demand, instead of replaying the log through the event stream.
- Add `Service.Search` and `GET /conversations/{id}/search`: finished parts
  whose text matches, newest first, with the run to widen the history back to.

## v0.1.0

- Add the conversation wire: `Service` and `NewHandler` serve one durable
  conversation per agent over HTTP and SSE, with chatstream/v1 events on one
  streamhub stream per conversation that does not end when a run does.
- Add the ports a host implements or supplies: `Runner` and `Run`, `Control`
  (with the optional `Bumper`), `Grants`, `Intercept`, `Authorize`, `Clock`.
- Add attachments (viewer or controller, deltas or committed-only), the input
  lease with expiry and takeover, cancel, in-band approvals with scopes and
  expiry, generations, reset, `Service.Submit` from Go and `Service.Observe`
  for runs the runner started.
- Add `Finalizer`: every `part.end` on the stream carries the part's complete
  content in `final`, filled from the deltas when the runner left it empty.
- Add `sqlitestore`, a `streamhub.Log` and the built-in `Control` in one SQLite
  database on `core/store`, and `memstore`, the in-memory `Control`.
- Add `chattest`: `RunnerConformance`, `ControlConformance`, a scripted runner,
  a manual clock and a counting ID source.
- Add `examples/chatserver`, the handler with the scripted runner on localhost.
