// Package acp speaks the Agent Client Protocol (ACP, agentclientprotocol.com)
// in both roles over one set of wire types: an agent built on [Server], and a
// client built on [ClientConn]. It targets ACP v1 and carries v2's resume
// (session/resume with replayFrom and replay_complete) so an agent written now
// does not change shape when v2 settles.
//
// # Layers
//
//   - Wire types (types.go, update.go): every v1 request, response and
//     session/update this package serves, with _meta kept as raw JSON per key.
//     A field or update kind the package does not model is kept whole and
//     written back unchanged.
//   - [Transport]: whole frames in and out. [NewStdioTransport] is
//     newline-delimited JSON; [StartProcess] runs an agent child on it. A
//     message-oriented medium (WebSocket, when ACP's remote transport RFD
//     settles) implements the same three methods and nothing else changes.
//   - [Conn]: symmetric JSON-RPC 2.0. Requests are served on their own
//     goroutine, notifications in wire order on the reading goroutine, and
//     [ConnOptions].Observe sees every frame as it is on the wire (where a
//     chatstream decoder or a trace hangs).
//   - [Server]: the agent side. It answers initialize from what the [Agent]
//     implements, keeps the connection's sessions, runs one turn per session
//     (holding later prompts in wire order), serves replayFrom on v1 only when
//     [ServerOptions].ResumeReplay advertises it,
//     turns session/cancel into a cancelled turn context and the "cancelled"
//     stop reason, and gives the agent a [Session] to send updates and ask for
//     permission through.
//   - [ClientConn]: the client side, a typed call per agent method.
//
// # Writing an agent
//
// Implement [Agent] (NewSession, Prompt) and any of [SessionLoader],
// [SessionResumer], [SessionLister], [SessionCloser], [ModeSetter],
// [ConfigOptionSetter], [Authenticator], [Steerer] and [ExtensionHandler]; Server
// advertises exactly what is implemented. Then:
//
//	srv := acp.NewServer(myAgent, acp.ServerOptions{Info: &acp.Implementation{Name: "my-agent"}})
//	err := srv.Serve(ctx, acp.NewStdioTransport(os.Stdin, os.Stdout))
//
// In Prompt, stream with s.Update(ctx, acp.AgentText("...")), announce tools
// with acp.StartToolCall and acp.UpdateToolCallFields, and gate them with
// s.RequestPermission. Return when the turn is over; honour ctx, which ends
// when the client cancels.
//
// # Extensions
//
// ACP extends through _meta and through methods whose names begin with "_".
// Advertise extensions in [ServerOptions].CapabilityMeta under reverse-DNS
// keys, serve their methods with [ExtensionHandler], and call or notify the
// client with [Session.Call] and [Session.Notify]. Extensions a client looks
// for at the top level of the initialize result go in
// [ServerOptions].InitializeMeta. Steering (_session/steering, mid-turn
// input) is built in: implement [Steerer], which is told the [Turn] each
// steer is for.
//
// # The other client
//
// harness/core/adapters/acp is the client role the harness adapters
// (claudeacp, codexacp, opencodeacp, piacp, copilotacp) use. It sits in a lower
// group and cannot import this module, so it keeps its own types; the
// acptest alignment tests pin both to one wire shape, and its conformance
// harness drives agents built here with that client. See DESIGN.md.
package acp
