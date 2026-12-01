# Changelog

This module is versioned independently with `core/delivery/vX.Y.Z` tags.

## Unreleased

## v0.1.0 — 2026-12-01

### Added

- `Destination` (kind + JSON config), `Payload` (bytes, media type, metadata and a `Subject`
  named by opaque id and revision), `Receipt`, `ProbeResult`, `RetryPolicy`.
- `Executor` and `Registry`: binds destination kinds to executors; `Deliver`, `DeliverOnce`,
  `Probe`, `EffectiveRetry`. Package-level `Deliver` and `Probe` use the built-in kinds.
- Built-in executors `file`, `api`, `cli` and `callback`, with probes.
- Retry with fixed backoff for errors marked `Retryable`; per-destination `retry` config with
  per-kind defaults; `AttemptsError`.
- `RenderTemplate` and `TemplateData`: config-authored text/template values over a payload,
  used for `api` bodies and by executors in other modules.
