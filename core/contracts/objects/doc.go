// Package objects is the shared contract for typed, versioned objects.
//
// A kind ([KindDef]) declares the JSON Schema (draft 2020-12) of an object's
// data, its lifecycle, index rules, allowed edges ([EdgeSpec]) and correlation
// rules. A definition is checked against the embedded meta-schema
// ([MetaSchema]) and then semantically, and it is identified by its name,
// version and definition hash ([KindDef.Hash], RFC 8785 JCS then SHA-256).
//
// An [Object] is the envelope every stored object carries: a ULID, the kind,
// kind version and definition hash that apply, a scope-rooted namespace,
// typed correlation IDs, the kind's data, system-owned meta and tag
// references. [ParseObject] and [Object.Validate] check the envelope alone;
// [Compiled.ValidateObject] and [Registry.ValidateObject] also check the data
// against its kind.
//
// [Registry] holds code kinds and runtime-registered kinds side by side in
// memory. [Kind] ties a Go type to its kind definition.
//
// Validation is strict: unknown properties, duplicate JSON keys and numbers
// outside the finite binary64 / safe-integer domain are rejected. The package
// holds no storage and no service. Consumers must bound input sizes before
// parsing.
package objects
