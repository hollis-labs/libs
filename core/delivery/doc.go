// Package delivery sends a payload to a destination and returns a receipt.
//
// A [Destination] is a kind and an opaque JSON config. An [Executor] is bound
// to each kind in a [Registry]; [Registry.Deliver] picks the executor for the
// destination's kind, runs it with the destination's retry policy, and returns
// a [Receipt]. [Deliver] does the same on a registry holding the built-in
// kinds: "file", "api", "cli" and "callback". Other kinds (for example the MCP
// executor in the sibling module mcp/delivery-mcp) are registered by the
// application on its own registry with [NewRegistry] or [Registry.Register].
//
// A [Payload] is bytes with a media type and string metadata, plus the
// [Subject] it is about: an opaque id and revision. The package knows nothing
// about what the subject is. The caller renders its own record into a payload
// and stores the receipts it gets back against that record.
//
// # Templates
//
// The "api" body and the MCP executor's tool arguments may be templates: every
// string leaf of the config value is a text/template evaluated against
// [TemplateData]. Only the config string is parsed; payload values are
// substituted as data and never executed. Fixed request shapes that used to be
// hard-coded per service are written as such templates in destination config.
//
// # Retry
//
// Each destination config may carry {"retry": {"max_attempts": n,
// "backoff_ms": ms}}. Only errors marked with [Retryable] are retried, after a
// backoff that starts at backoff_ms and doubles per attempt up to [MaxBackoff]
// (see [Backoff]). An executor supplies the defaults through [Executor.DefaultRetry].
package delivery
