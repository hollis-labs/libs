// Package runtimes is the canonical vocabulary for agent CLI runtimes: which
// runtimes exist ([ID]), the launch modes a runtime can be driven in ([Mode]),
// and the runtime capabilities a launcher may rely on ([Capability]).
//
// The vocabulary is shared by libraries and apps. The per-runtime
// facts — binary, aliases, which modes and capabilities each runtime actually
// has, where it reads its files — belong to harness/core/adapters/registry.
// See the module migration guide for consumer cutover. Permission posture is not
// here either; it belongs to security/policy/permission.
//
// Every enum is closed. There are no aliases and no legacy spellings: the
// legacy "app-server", "serve-http", "subprocess" and "claude-print" modes
// have no constants here and are not Valid. A host that receives a spelling
// from outside normalizes
// it at its own boundary.
//
// This package imports only the standard library, and nothing from its parent
// module.
package runtimes
