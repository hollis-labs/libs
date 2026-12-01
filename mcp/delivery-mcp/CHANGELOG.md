# Changelog

This module is versioned independently with `mcp/delivery-mcp/vX.Y.Z` tags.

## Unreleased

## v0.1.0 — 2026-12-01

### Added

- `Executor`: the `mcp` destination kind for `core/delivery`. Calls one tool on an MCP server
  over stdio or streamable HTTP through `mcp/plugin-mcp`'s `go-mcp/client`; tool arguments are
  a `delivery.RenderTemplate` template in destination config.
- `Probe`: command check for stdio, then connect and ping.
