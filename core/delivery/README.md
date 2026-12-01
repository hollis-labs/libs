# core/delivery

Deliver a payload to a destination and get a receipt back.

```go
reg := delivery.NewDefaultRegistry(baseDir)  // file, api, cli, callback
_ = reg.Register("mcp", deliverymcp.Executor{}) // optional, from mcp/delivery-mcp

receipt, err := reg.Deliver(ctx, delivery.Destination{
	Name:   "inbox",
	Kind:   "api",
	Config: json.RawMessage(`{"base_url":"https://inbox.example.com","path":"/items",
	  "body":{"title":"{{.Metadata.title}}","text":"{{.Body}}"}}`),
}, delivery.Payload{
	Subject:   delivery.Subject{ID: item.ID, Revision: item.Revision},
	MediaType: "text/markdown",
	Body:      rendered,
	Metadata:  map[string]string{"title": item.Title},
})
// store receipt against item.ID / item.Revision
```

The package does not know what a subject is. The caller renders its own record into a
`Payload` and stores the `Receipt` against that record.

## Kinds

| Kind | Delivers | Probe |
|---|---|---|
| `file` | Writes the body to `root/<path_template>/<file_name>`. | Root's parent directory exists. |
| `api` | HTTP request; the raw body, or a JSON `body` template. | TCP dial; optional `health_path` GET. |
| `cli` | Runs a command with the body on stdin and `DELIVERY_*` variables. | Command and `working_dir` exist. |
| `callback` | POSTs `{generator, subject, metadata}` to `target`. | Config only; never dials. |

New kinds are added by registering an `Executor`. The MCP executor lives in
`mcp/delivery-mcp`, because `core` may not import `mcp`.

## Retry

`{"retry": {"max_attempts": 3, "backoff_ms": 500}}` in any destination config. Only errors
marked with `delivery.Retryable` are retried, after `backoff_ms` doubling per attempt up to
one minute. Defaults: `file` one attempt; `api`, `cli`, `callback` three attempts from 500 ms.

## Credentials

- `cli` commands inherit only `EnvAllowlist` (PATH, HOME, USER, LOGNAME, LANG, LC_*, TZ,
  TMPDIR). The destination adds more with `env`: `NAME=value`, or a bare `NAME` to pass one
  variable through.
- A failed `cli` run reports its exit status. Its stderr is left out unless
  `stderr_in_error: true` (then at most 512 bytes of the first line).
- `api` receipts, errors and probe messages show the configured URL text when it names a
  `$VAR`, never the expanded value. User info is dropped and query values are `REDACTED`.
- `file` writes never follow a symlink out of `root` and never write through an existing
  symlink.
- `timeout_seconds` is used as given; unset means 30 s.

## Templates

String leaves of an `api` body (and of the MCP executor's `arguments`) are `text/template`s
over `TemplateData`: `.Subject.ID`, `.Subject.Revision`, `.MediaType`, `.Body`, `.Metadata.<key>`,
`.Destination`. Functions: `truncate N`, `json`. Payload values are data and are never
parsed as templates. A fixed request shape for a particular service is written as such a
template in that destination's config instead of as Go code.
