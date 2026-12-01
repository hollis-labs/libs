# launchspec

Standard-library-only launch contracts: `Assignment`, `RunPolicy`,
`LaunchRecord`, `LaunchProfile`, and the `capabilities` and `runtimes`
vocabularies. The root package is `launchspec`.

This independent module extracts `llm/core/contracts` without changing its
wire tags, validation, profile overlay/resolution or enum behavior. It belongs
in `core` so all consumer groups can use it without an LLM module dependency.

## Status and use

The first independently versioned release is `v0.1.0` (Git tag
`core/launchspec/v0.1.0`). Use a published tag when updating consumers. Existing
consumers still use `llm/core/contracts`; that implementation remains temporarily
until the consumer dependency closures can migrate. This is not a permanent
second implementation. See [MIGRATION.md](MIGRATION.md) for the release and removal
sequence.

```go
import "github.com/hollis-labs/libs/core/launchspec"

a := launchspec.Assignment{
    Agent: launchspec.AgentRef{Name: "incident-triage"},
    Run: launchspec.RunPolicy{
        Lifetime: launchspec.LifetimeOneShot,
        Resume: launchspec.ResumeNever,
    },
    Task: launchspec.Task{Input: "triage alert 4412"},
}
err := a.Validate()
```

A runnable example lives in [examples/hello](examples/hello/main.go).
The module uses Go 1.26.9, matching its source module, and has no external
requirements. Releases use independent `core/launchspec/vX.Y.Z` tags.

## Contract boundaries

- Grants are ceilings. Hosts enforce them and record unenforced grants in
  `GrantDiagnostic`; this package never launches, authorizes or persists.
- `EffectiveTrust` can only lower trust. Requester and correlation fields are
  opaque couriers, not authorization inputs.
- `LaunchProfile` owns the existing `launch_profile/2` Go payload, selected
  shape/enum validation, `Overlay`, `Resolve` and `ResolvedModel`. It supplies
  no JSON Schema document or universal schema validator. Catalog compatibility
  requires separate verification; a matching schema name is insufficient.
- Assignment `Limits` uses pointers, preserving explicit zero. Profile
  `LaunchLimits` uses scalars, where zero means unset. Overlay map keys merge;
  MCP server lists replace, with nil preserving and an empty list clearing.
  These semantics are preserved, not reconciled with another schema here.
- `Digests` carries four opaque strings. Hash algorithms, canonicalization and
  definition digests remain with their existing owners.
- `capabilities` names assignment requirements; `runtimes` names runtime IDs,
  modes and capabilities. They are distinct vocabularies. Provider support
  facts live in `harness/core/adapters/registry`, permission decisions in
  `security/policy/permission`, definition parsing in `mesh/core/agentdefv1`,
  and materialization in `harness/core/workspace`.

## Development

From the repository root:

```sh
scripts/check -race core/launchspec
scripts/check-layout
scripts/check-one-way
```

The imported tests retain the original wire goldens and enum/validation tests.
Extraction regression tests cover overlay edge cases and opaque digest bytes.
JSON tags are tested; YAML tags are preserved without adding a YAML dependency.

MIT; see the repository [LICENSE](../../LICENSE).
