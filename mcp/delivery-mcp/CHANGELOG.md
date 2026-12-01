# Changelog

This module is versioned independently with `mcp/delivery-mcp/vX.Y.Z` tags.

## Unreleased

## v0.2.0 — 2026-12-01

### Security

- stdio servers no longer inherit the delivering process's environment. They get only
  `EnvAllowlist`, then the destination's `env` (a bare `NAME` passes one variable through).
- A malformed `env` entry is an error. It used to be dropped silently. The message never
  shows a value.

### Fixed

- A tool result marked `isError` is a failed (retryable) delivery. It used to count as a
  receipt.
- `timeout_seconds` is honoured as given (it used to be raised to at least 30s).
- Exponential backoff between attempts comes from `core/delivery`'s retry loop: an app that
  requires `core/delivery` v0.2.0 or later gets it (this module still requires v0.1.0).

## v0.1.0 — 2026-12-01

### Added

- `Executor`: the `mcp` destination kind for `core/delivery`. Calls one tool on an MCP server
  over stdio or streamable HTTP through `mcp/plugin-mcp`'s `go-mcp/client`; tool arguments are
  a `delivery.RenderTemplate` template in destination config.
- `Probe`: command check for stdio, then connect and ping.
