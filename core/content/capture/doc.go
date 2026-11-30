// Package capture is the capture v1 wire contract: the JSON documents a capture
// client (a browser extension, a notes app) exchanges with the service that
// accepts captures.
//
// The language-neutral source of truth is the set of JSON Schema 2020-12
// files and the OpenAPI 3.1 document embedded here unchanged ([Artifacts]).
// The wire version stays in the schema ids and schema_version values (v1).
// Additive optional fields may be added within v1; removing a field, changing
// its meaning or changing a discriminator requires a new major contract.
//
// The v1 contract set also defines Reader documents (reader items, commands,
// collections, the change feed). Their schema files are carried so the set
// stays intact, and the capture manifest response embeds a Reader item, but
// this package declares no Reader types: such values stay raw JSON
// ([CaptureManifestResponse.ReaderItem], [CapabilityDiscovery.Reader]).
//
// The Go types bind the capture-side documents at service edges, and the
// Decode functions decode them strictly (closed objects, one value, the
// expected schema_version). They are not a JSON Schema validator; validate
// against the embedded schemas in the application before trusting input.
package capture
