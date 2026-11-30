// Package acprunner runs agent/chat turns on an ACP agent: a chat.Runner whose
// turns are session/prompt calls, decoded into chatstream events by the
// chatstream ACP decoder.
//
// One Runner drives one agent process (or other transport) and keeps one ACP
// session per conversation. A conversation's first turn creates its session
// with the configured cwd and MCP servers. When the agent's connection ends,
// the next turn starts the agent again and resumes each conversation's session
// (session/resume, else session/load); a session that cannot be resumed is
// replaced by a new one and the conversation is sent on Replaced.
//
// Approvals are ACP permission requests: approval.request carries the
// JSON-RPC id as its approval id, and Answer selects the offered option that
// matches the decision (allow once, allow always for a conversation or
// standing grant, reject once). Cancel sends session/cancel; the agent's
// "cancelled" stop reason ends the run with run.abort, and a permission
// request still waiting is answered "cancelled".
//
// Turn.Context and Turn.Meta are not sent: ACP has no slot for them yet. They
// belong to the T1 extensions (an _meta key on session/prompt).
//
// The ACP decoder's tool_result final carries status, content and raw_output
// but no "text", which agent/chat requires of a whole tool_result part; the
// runner adds it (the content's text, else the raw output, else the status).
package acprunner
