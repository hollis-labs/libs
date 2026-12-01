# Launch contracts in llm/core

Zero-dependency agent contracts: Assignment, RunPolicy, LaunchRecord, and the capabilities and runtime vocabularies.

## Status

These packages are part of the released `llm/core` module and have consumers:
`agent/core/toolselect/launch`, `mesh/core/agentdefv1/cmd/agentdef`, and runtime
users throughout `harness/core`, as well as external callers.

The independent destination is [`core/launchspec`](../../../core/launchspec),
with its own first release `core/launchspec/v0.1.0`.
This implementation remains temporarily so existing consumers stay buildable
until the destination is published and their import/dependency closures migrate.
It is not a permanent duplicate. Follow the destination's
[migration guide](../../../core/launchspec/MIGRATION.md) for publication and
clean-break removal; this stage changes no consumer pins.

## Install

```sh
go get github.com/hollis-labs/libs/llm/core/contracts
```

## Usage

```go
package main

import (
	"fmt"

	agentcontracts "github.com/hollis-labs/libs/llm/core/contracts"
)

func main() {
	a := agentcontracts.Assignment{
		Agent: agentcontracts.AgentRef{Name: "incident-triage"},
		Run:   agentcontracts.RunPolicy{Lifetime: agentcontracts.LifetimeOneShot, Resume: agentcontracts.ResumeNever},
		Task:  agentcontracts.Task{Input: "triage alert 4412"},
	}
	if err := a.Validate(); err != nil {
		fmt.Println("invalid:", err)
		return
	}

	// The host that launches it records what it actually granted.
	rec := agentcontracts.LaunchRecord{
		Digests:        agentcontracts.Digests{Assignment: "sha256:..."},
		EffectiveTrust: agentcontracts.EffectiveTrust(agentcontracts.TrustTrusted, agentcontracts.TrustNormal),
	}
	fmt.Println(rec.Digests.Assignment, rec.EffectiveTrust)
}
```

The same program lives in [`examples/hello`](./examples/hello/main.go).

## Compatibility

These packages are versioned with `llm/core`, not as a separate contracts
module. Pin an actual published `llm/core` version and consult its
[CHANGELOG.md](../CHANGELOG.md). Migration changes Go type identity and requires
callers and their affected dependencies to move together, without shims.

`LaunchProfile` includes the `launch_profile/2` payload, selected shape/enum
validation, overlay/resolution and model selection. It supplies no JSON Schema
artifact. Matching catalog schema names do not establish compatibility;
profile alignment is separate from this extraction.

## Out of scope

- Provider descriptors and execution stay in `harness/core/adapters`. Package
  `runtimes` names the runtimes, modes and runtime capabilities; provider support
  facts belong to `harness/core/adapters/registry`.
- Permission decisions: `Grants.Permissions` is an opaque list of rule tokens that `security/policy/permission` interprets.
- The `harness/core/workspace` materialization manifest: a host assembling a full persisted launch record attaches it around `LaunchRecord`.
- The agent definition file format, its parser and digest (`mesh/core/agentdefv1`).
- Hooks and tool selection.
- Anything that launches, enforces or persists: this module is pure data.

## Development

```sh
gofmt -l .
go vet ./...
go test -race -count=1 ./...
```

From the repository root, `scripts/check llm/core` runs the module checks.

## License

MIT — see [LICENSE](../../../LICENSE).
