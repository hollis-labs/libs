// Package deliverymcp is the MCP executor for core/delivery: it delivers a
// payload by calling one tool on an MCP server, over stdio (a subprocess) or
// streamable HTTP.
//
// It is a separate module because an MCP client comes from mcp/plugin-mcp
// and core may not import mcp. Register it on a delivery.Registry under
// [Kind]:
//
//	reg := delivery.NewDefaultRegistry(baseDir)
//	_ = reg.Register(deliverymcp.Kind, deliverymcp.Executor{})
//
// The tool's arguments are the destination's "arguments" config rendered with
// delivery.RenderTemplate, so a fixed argument shape for a particular server
// is destination config, not Go code.
package deliverymcp
