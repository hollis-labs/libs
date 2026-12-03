// Package contracts is the root of the shared contract specs: the types,
// JSON Schemas and validation that producers and consumers of a shared
// primitive must agree on. Each spec is its own package below this module:
//
//   - objects: the object envelope, the kind definition and its meta-schema,
//     edge specs, definition hashes, an in-memory kind registry and the
//     generic Model helper [objects.Kind].
//   - tag: the tag kind.
//   - comment: the comment kind.
//   - collection: the collection kind, an ordered set of objects.
//   - forum: the forum, thread and post kinds.
//   - document: the document kind.
//   - attachment: the attachment kind, a reference to a stored blob.
//   - inbox: the inbox-item kind, something waiting for review.
//   - directive: the directives/1 contract, a directive parse result and
//     the command registry (a wire contract, not a kind).
//
// The specs hold no storage and no service. App-private types stay with the
// app.
package contracts
