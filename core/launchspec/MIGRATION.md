# Migration to core/launchspec

This is a destination-first extraction of `llm/core/contracts` at libs commit
`ace7c37586dcc1b57506f9e53f20c6fd8342e4a5`. It includes the capability and runtime
vocabularies, examples and existing tests. `scripts/import-repo` imported the
narrowed history; original authors and dates remain in that history. Earlier
removed lifecycle/status APIs are not resurrected.

## Import provenance

A disposable clone pinned to that source commit was narrowed with
`git filter-repo` to `llm/core/contracts/` and the parent `llm/core/go.mod` and
`go.sum`. The contracts directory became the clone root. Historical contracts
module metadata was named `legacy-go.mod`/`legacy-go.sum` to avoid colliding
with the parent metadata; those historical files were already absent at the
source tip and remain absent here. No canonical source was rewritten.

The narrowed source HEAD is `ed30951f83636f67de7d60cf18b6ee678ae20449`.
`scripts/import-repo --module-root` preserved its 44 commits under
`core/launchspec`, rewrote module imports and removed per-module instructions
and license files. No tags were carried. The parent module requirements were
initially preserved by the importer at their original versions, then removed
from this independent module after verifying that its entire package and test
dependency closure uses only this module and the standard library. Its Go
1.26.9 directive is retained. Obsolete standalone lint configuration is removed;
repository module checks apply.

## Imports and type identity

| Existing package | Destination package | Package name |
|---|---|---|
| `github.com/hollis-labs/libs/llm/core/contracts` | `github.com/hollis-labs/libs/core/launchspec` | `launchspec` |
| `github.com/hollis-labs/libs/llm/core/contracts/capabilities` | `github.com/hollis-labs/libs/core/launchspec/capabilities` | `capabilities` |
| `github.com/hollis-labs/libs/llm/core/contracts/runtimes` | `github.com/hollis-labs/libs/core/launchspec/runtimes` | `runtimes` |

Update root selectors from `contracts.` to `launchspec.` when using unaliased
imports. Tests and examples need the same import migration. Named Go types at
the two paths are different even when their wire representation is identical.
Move callers and dependencies that exchange these types together. There are
no forwarding packages, aliases, deprecated stubs or automatic conversions.

## Publication and cutover

1. Review and publish `core/launchspec` independently. Recommend `v0.1.0` as its
   first version; it is not published by this candidate. Finalize the changelog
   before tagging. Leave existing consumers and their pins unchanged until
   that version is available to consumers.
2. Migrate and release `mesh/core`: change the capability import in
   `agentdefv1/cmd/agentdef/main.go` and add the actual published launchspec
   version to `go.mod`. Preserve its definition validation and digest fixtures.
3. Migrate and release `harness/core`: change the runtime imports throughout
   `adapters`, `boot`, `agentlaunch` and `workspace`, including tests and
   examples. Add the published launchspec pin and update its mesh pin to the
   migrated mesh release. Runtime types in exported descriptors, plans,
   bindings and rendering APIs require their caller closure to migrate.
   Run provider, launch hash, rendering and materialization fixtures.
4. Migrate and release `agent/core`: update `toolselect/launch` and its tests
   from `contracts.Assignment` to `launchspec.Assignment`; add the published
   launchspec pin and update mesh and any affected dependency closure. Its
   existing mesh pin is older than harness's; select compatible published
   versions, not assumed lockstep version numbers.
5. Migrate external callers' direct imports together with their affected
   dependency pins, then let applications adopt those releases independently.
   Re-scan supported callers before removal; this repository cannot establish
   complete external coverage. Retain `llm/core` requirements wherever other
   LLM packages are still used; extraction alone does not remove them.
6. Once the migrated releases provide a supported path for consumers, remove
   `llm/core/contracts` (including `capabilities` and `runtimes`) and release
   that `llm/core` change with an explicit breaking-change note. Older published
   llm releases remain usable by applications that have not upgraded yet.

The old implementation remains temporarily so this additive destination
release leaves current consumers buildable. This staging interval ends with
consumer closure migration and source deletion; it is not an endorsed permanent
duplicate. Avoid parallel feature work during the interval. If a source fix is
needed, re-establish equivalence before releasing either implementation.

At the extraction base, mesh, harness and agent each require `llm/core v0.2.0`;
harness requires `mesh/core v0.11.0` and agent requires `mesh/core v0.4.0`.
These are existing pins, not recommendations for the migration. No new
requirement should reference a nonexistent release. Temporary local replaces
may be used for closure verification and must be discarded before committing.

## Semantics and schema compatibility

Only ownership, import paths and the root package name change. Preserve JSON
and YAML tags, validation errors, closed enum spellings, profile parent order,
zero/unset/clear semantics, model selection and digest strings. Digest/hash
implementations and JSON Schema artifacts in other modules stay with their
owners. `LaunchProfileSchema` remains `launch_profile/2`.

A catalog using the same schema identifier is not proof of compatibility.
Known profile representation drift needs separate alignment; this extraction
neither changes the payload nor treats divergence as intentional. It adds no
catalog integration, generalized schema library or schema conversion.
