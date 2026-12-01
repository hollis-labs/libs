# Changelog

This module is versioned independently with `core/delivery/vX.Y.Z` tags.

## Unreleased

## v0.2.0 — 2026-12-01

### Security

- `cli` destinations no longer inherit the delivering process's environment. The command gets
  only `EnvAllowlist` (PATH, HOME, USER, LOGNAME, LANG, LC_*, TZ, TMPDIR), then the
  destination's `env` (a bare `NAME` passes one variable through), then the `DELIVERY_*`
  variables. A malformed `env` entry is an error that does not show its value.
- `api` destinations no longer put env-expanded URLs, which may hold tokens, into the receipt
  reference, errors or probe messages. They show the configured text when it names a `$VAR`
  (else the URL), never user info, and every query value as `REDACTED`.
- `cli` errors carry the exit status, not the command's stderr (which may echo credentials).
  `stderr_in_error: true` opts in to at most 512 bytes of its first line.
- `file` destinations resolve symlinks before creating or writing anything: a symlinked
  directory cannot lead a write outside `root`, and an existing symlink is never written
  through.

### Changed

- `timeout_seconds` is honoured as given (it used to be raised to at least 30s); unset means
  30s.
- Retries back off exponentially: `backoff_ms`, doubling per attempt, capped at `MaxBackoff`
  (1 minute). New `Backoff(policy, attempt)`.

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
