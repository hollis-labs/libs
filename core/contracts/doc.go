// Package contracts is the root of the shared contract specs: the types,
// JSON Schemas and validation that producers and consumers of a shared
// primitive must agree on. Each spec is its own package below this module:
//
//   - objects: the object envelope, the kind definition and its meta-schema,
//     edge specs, definition hashes, an in-memory kind registry and the
//     generic Model helper [objects.Kind].
//   - tag: the tag kind.
//   - comment: the comment kind.
//
// The specs hold no storage and no service. App-private types stay with the
// app.
package contracts
