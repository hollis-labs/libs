# core/content/capture — capture contract v1

The capture v1 wire contract: JSON Schema 2020-12 files under `schema/`, the
OpenAPI 3.1 document `openapi.json`, `contract-manifest.json` and a fixture
corpus under `fixtures/`. These files are the language-neutral source of truth
and are embedded unchanged (`capture.Artifacts()`); a test pins every file's
SHA-256 to the original v1 contract set.

## Versions

- Capture manifest: `fe.capture.v1`; manifest response `fe.capture.result.v1`;
  completion `fe.capture.completion.v1`; status `fe.capture.status.v1`.
- Capability discovery: `fe.capabilities.v1`.
- The same contract set defines Reader documents (`fe.reader.*.v1`). Their
  schemas are carried so the set stays intact (the manifest response embeds a
  Reader item), but this package declares no Reader Go types.

Additive optional fields may be added within v1. Removing a field, changing a
field's meaning, or changing a discriminator requires a new major contract.
Schema `$id` values are stable identifiers, not a requirement to fetch schemas
over the network.

## Go

```go
envelope, err := capture.DecodeCaptureEnvelope(body)
```

The Decode functions decode strictly: closed objects (unknown fields are
rejected), exactly one JSON value, and the expected `schema_version`. They do
not evaluate the schemas (patterns, enums, required fields, discriminators).
The package is standard-library only, so an application that accepts captures
validates the input against the embedded schemas with a JSON Schema 2020-12
validator of its choice before handing it to these types.

## Consuming the contract from another language

Vendor the files from one reviewed libs commit and record that commit beside
them; do not maintain parallel hand-written declarations. Register every file
under `schema/` by its `$id` in a JSON Schema 2020-12 validator, compile the
roots named in `contract-manifest.json`, and generate API types from
`openapi.json`. A consumer conformance test should accept the valid fixtures
and reject every `invalid-*` fixture.
