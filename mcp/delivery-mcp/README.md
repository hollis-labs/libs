# mcp/delivery-mcp

The MCP executor for [`core/delivery`](../../core/delivery): deliver a payload by calling a
tool on an MCP server. A separate module because the MCP client comes from
`mcp/plugin-mcp`, and `core` may not import `mcp`.

```go
reg := delivery.NewDefaultRegistry(baseDir)
_ = reg.Register(deliverymcp.Kind, deliverymcp.Executor{ClientName: "my-app", ClientVersion: "1.2.0"})
```

Destination config:

```json
{
  "transport": "http",
  "base_url": "http://127.0.0.1:7000/mcp",
  "tool": "notes.capture",
  "arguments": {
    "title": "{{.Metadata.title | truncate 160}}",
    "body": "{{.Body}}",
    "idempotency_key": "my-app:{{.Subject.ID}}:{{.Subject.Revision}}"
  },
  "retry": {"max_attempts": 3, "backoff_ms": 500}
}
```

`transport` is `stdio` (default; `command`, `args`, `env` as `KEY=VALUE` or a bare `KEY` to pass one variable through; the server inherits only `EnvAllowlist` from the process, never its credentials) or `http`
(`base_url`, `headers`). `tool` is required. Each delivery opens and closes its own
connection; retries are left to `core/delivery`. The receipt reference is
`mcp:<tool>:<first text content of the result>`.
