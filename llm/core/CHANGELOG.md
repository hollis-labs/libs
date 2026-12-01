# Changelog

All notable changes to the `llm-core` module are documented here (the module was `llm-core` in the substrate repository). The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the module adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). Releases are tagged
`llm/core/vX.Y.Z`. Repository-level changes (tooling, CI, docs) are in the root
`CHANGELOG.md`.

## [Unreleased]

- Add `contracts.LaunchProfile` (schema `launch_profile/2`): the common launch
  profile for every host. It covers harness, model (tier, name, vendor, effort),
  per-harness model tiers, the permission mode (`default`, `accept-edits`,
  `plan`, `auto`, `yolo`), env and secret-referenced env files, MCP servers,
  limits, placement, and app extensions. `Resolve` layers a profile over its
  ordered `extends` chain, `Overlay` applies a deployment or per-launch layer,
  and `ResolvedModel` picks the concrete model.

## [0.5.0] - 2026-11-20

- Add `llmtypes.CacheHint.TTL` and `ValidateTTL` for optional prompt-cache
  lifetimes (`5m` or `1h`). Empty retains the provider default and the existing
  JSON shape. Providers without TTL support may ignore the hint.

## [0.4.0] - 2026-10-18

### Added

- `modelsdev`: safe refresh health, bounded fetch/body options, configurable failure backoff, source-bound cache schema 2, and atomic model/fetch-timestamp reads. Old unbound caches require explicit source ownership via `WithLegacyCacheSource`.

### Fixed

- Keep last-good catalog data through invalid/empty/oversized responses and cache write failures; serialize client refresh publication and callbacks, bound retries after stale-cache failures, and wait for in-flight work during shutdown.
- `pricesource`: use atomic catalog reads for consistent price provenance across refreshes. `LastFetchedAt` hydrates disk state on first read.

## [0.3.0] - 2026-10-18

### Changed

- Require Go 1.26.9, the patched toolchain used for release validation.

### Added

- `modelsdev`: provider-specific canonical identity, type/status/description, request metadata, reasoning controls, structured-output and capability availability, input limits, audio rates and context tiers. The default API URL requests all model types. Prices use USD per million provider-native tokens.
- `modelsdev.Pricing.UnknownRates` and `UnknownPricing`: missing/null JSON rates remain unknown; explicit zero remains free. Existing keyed numeric Go literals retain known-zero semantics; `Pricing` is no longer comparable because it carries a tier slice.

### Fixed

- `costcalc` and `pricesource` preserve rate availability through catalog lookups and frozen offline tables, so missing rates produce partial costs instead of silently free usage. Context-dependent pricing is unknown in the context-free snapshot; audio dimensions remain unpriced.
- Version the models.dev disk cache to preserve availability. Legacy caches remain usable offline with ambiguous zero rates/false flags marked unknown, and are refreshed even when their timestamp is recent. Historical ledger snapshots are unchanged.

## [0.2.0] - 2026-10-15

- Module path is now `github.com/hollis-labs/libs/llm/core` (was `github.com/hollis-labs/substrate/llm-core`); the substrate path and its `llm-core/vX.Y.Z` tags no longer exist. Tags are `llm/core/vX.Y.Z`. Package paths below are relative to the module root; entries from before this release keep the former `llm-core/` prefix.

### Added

- `llm-core/guard`: call admission for LLM resources. `CircuitBreaker` admits exactly one half-open probe, ignores results from calls admitted before a state change, and reclaims a probe that never reports after `ProbeTimeout`. `Classify`, `HTTPError` and `ParseRetryAfter` sort errors into quota, auth, transient, request, connection and canceled, with the provider's retry-after (`Retry-After` in seconds or as a date, or `retry-after-ms`). `Cooldown` records per resource, account and model when a key may next be tried, using the retry-after or a capped exponential `Backoff`; a request-scoped error sets none and an auth error covers the whole account. `Guard` combines the cooldown, an optional `QuotaCheck` and a breaker per resource and account into one `Decision`. Standard library only; state is in memory.
- `llm-core/usageledger`: cost kinds on `Row` (`api_billed`, `api_estimated`, `subscription_equivalent`, `local_compute`) and price-snapshot provenance (`Source`, `AsOf`, `UnknownRates`), all omitted when empty; `Row.Validate`.
- `llm-core/costcalc`: the `PriceSource` seam, `PriceFromSource`, and partial costs (`UnpricedTokens`, `Partial`) with `Kind`/`IsBill` on `Cost`.
- `llm-core/pricesource`: new package of price sources (models.dev adapter, override tables, LiteLLM-style parser, chain, atomic swap, offline file cache) with migration notes.
- `llm-core/quota`: usage limits over explicit windows that never share a counter (calendar day, ISO week or month in a named time zone, following the local wall clock across daylight-saving changes; rolling; provider-reported with a reset time), in native units. `Limiter` offers `Check`, and `Reserve` / `Commit` / `Cancel` for estimate-then-reconcile on streaming responses, answering `Decision{Allowed, Remaining, RetryAfter, Reason}`, with an injectable clock. Stores: `MemoryStore`, `SeededStore` (seeded from the application's own history) and `SQLStore` (reads the application's events table through `database/sql`; never opens a database, writes or deletes rows). `llm-core/quota/quotatest` is a conformance suite for stores. The package README maps `llmcontracts.TokenRateTracker` and the rate and budget helpers elsewhere in the organization onto it; nothing existing changed.

### Changed

- `llmcontracts.CircuitBreaker` runs on `guard.CircuitBreaker`. This changes behaviour for existing callers. Half-open used to admit every caller that called `IsOpen` until a result arrived. It now admits one probe and refuses everyone else until the probe reports, or until one cooldown has passed without a report. A caller that is admitted and never calls `RecordSuccess` or `RecordFailure` now holds other callers off for one cooldown. The API is unchanged.

### Deprecated

- `llmcontracts.CircuitBreaker`: use `guard.CircuitBreaker` or `guard.Guard`.

## v0.1.0 — 2026-10-03

First release of the llm-core module: the packages of seven former Hollis Labs modules, moved in with their git history.

### Added

- `llm-core/llmtypes`: Transport-agnostic request, response, tool and stream-event types shared across LLM integrations (from `go-llm-types`, 16 commits of history).
- `llm-core/llmcontracts` and `llm-core/llmcontracts/contracttest`: The provider interface, optional capability extensions, shared types and pure rate-budget helpers for LLM provider adapters (from `go-llm-contracts`, 11 commits of history).
- `llm-core/embedcontracts`: Shared text-embedding interfaces and data shapes (from `go-embed-contracts`, 7 commits of history).
- `llm-core/usageledger`: A disjoint LLM token-usage ledger: a fixed core plus dimensions, per-component provenance and derived totals (from `go-usage-ledger`, 5 commits of history).
- `llm-core/modelsdev`: A cached client for the models.dev API: LLM provider and model metadata with pricing, limits, modalities and capabilities (from `go-modelsdev`, 13 commits of history).
- `llm-core/costcalc`: Cost calculation over disjoint usage components: a `usageledger` Usage priced with `modelsdev` Pricing (from `go-modelsdev-catalog-helpers`, 5 commits of history).
- `llm-core/contracts`, `llm-core/contracts/capabilities` and `llm-core/contracts/runtimes`: The shared contract types for launching an agent, and the capability and runtime vocabularies (from `agent-contracts-leaf`, 12 commits of history).

Each lib keeps its own `CHANGELOG.md` (the history of the old module, as written) and has a `MIGRATION.md` with the old and new import paths.

### Changed

- The old modules' release tags were not carried over; this is the first release of the module.
- Import paths in code, documentation and tests moved to `github.com/hollis-labs/libs/llm/core/...`, mechanically; no symbol was renamed or changed.
- The package clause of the root of `contracts` changed from `agentcontracts` to `contracts`, to match its directory. Callers that already import it under the alias `agentcontracts` need only the new import path.
- The package of `go-modelsdev` lived in that repository's `modelsdev/` directory and is now `llm-core/modelsdev` itself.
- No third-party requirement was raised: the merged `go.mod` carries the versions the old modules pinned (`github.com/cenkalti/backoff/v5` v5.0.3, `github.com/stretchr/testify` v1.11.1 and its indirect set).
- Code that used to pin a sibling at a tag now builds against the sibling's source in this module, at `main` of its old repository: `llmcontracts` against `llmtypes` (was `go-llm-types` v0.3.0, now v0.5.1), `costcalc` against `modelsdev` (was `go-modelsdev` v0.2.0, now v0.3.0 plus 3 commits) and `usageledger` (was `go-usage-ledger` v0.1.0, now v0.1.0 plus 2 commits).

### Removed

- `status.go` and its tests from `contracts`: `InstanceStatus`, `WaitingReason`, `StoppedReason`, `StoppedCause`, `StoppedDetail`, `A2ATaskState` and `InstanceStatus.ToA2A`. The old seven-state status is superseded by the mesh contracts; the git history of `llm-core/contracts` keeps the file.
