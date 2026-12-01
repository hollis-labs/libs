# acp

`github.com/hollis-labs/libs/agent/acp` speaks the
[Agent Client Protocol](https://agentclientprotocol.com) in both roles over
one set of wire types. It targets ACP v1 and carries v2's resume
(`session/resume` with `replayFrom`) so agents written now keep their shape
when v2 settles. The core package uses only the standard library.

| Package | What it is |
| --- | --- |
| `acp` | Wire types, the frame `Transport` (stdio now, WebSocket later), a symmetric JSON-RPC `Conn`, the agent side (`Server`) and the client side (`ClientConn`). |
| `acp/acptest` | `RunClientConformance`, which drives any agent command with the libs client role and the chatstream ACP decoder; `EchoAgent`, a fake agent; `Main`, which runs both from a test binary. |
| `acp/acprunner` | An `agent/chat` runner whose turns are ACP prompts. It passes `chattest.RunnerConformance`. |

## An agent

```go
type agent struct{}

func (agent) NewSession(ctx context.Context, req acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	return acp.NewSessionResponse{SessionID: newID()}, nil // req.Cwd, req.MCPServers
}

func (agent) Prompt(ctx context.Context, s *acp.Session, req acp.PromptRequest) (acp.PromptResponse, error) {
	_ = s.Update(ctx, acp.AgentText("hello"))
	return acp.PromptResponse{StopReason: acp.StopEndTurn}, nil
}

srv := acp.NewServer(agent{}, acp.ServerOptions{Info: &acp.Implementation{Name: "my-agent"}})
err := srv.Serve(ctx, acp.NewStdioTransport(os.Stdin, os.Stdout))
```

Add `SessionLoader`, `SessionResumer`, `SessionLister`, `SessionCloser`,
`ModeSetter`, `ConfigOptionSetter`, `Authenticator` or `ExtensionHandler` and
the server advertises and serves them. `session/cancel` cancels `Prompt`'s
context, and the server always answers a cancelled turn with
`stopReason: "cancelled"`. A prompt sent during a turn is held and runs after
it; a `session/cancel` or `session/close` answers held prompts `-32800`.
`session/resume` honours `replayFrom` (a v2 field) on a v1 connection only
when `ServerOptions.ResumeReplay` advertises it. Extensions go in
`ServerOptions.CapabilityMeta` under reverse-DNS keys; their `_`-prefixed
methods go through `ExtensionHandler`.

## Conformance

```go
func TestMain(m *testing.M) { acptest.Main(); os.Exit(m.Run()) }

func TestMyAgent(t *testing.T) {
	acptest.RunClientConformance(t, acptest.Target{
		Command:          []string{"my-agent", "acp"},
		PermissionPrompt: "a turn that asks for permission once",
		LongPrompt:       "a turn that runs until cancelled",
	})
}
```

The harness runs these steps in order:

1. A new session with cwd and mcpServers.
2. A turn with one permission request.
3. A cancelled turn.
4. A killed process.
5. A resume in a new process, with `session/load`.
6. A resume with `session/resume`: with `replayFrom` and exactly one
   `replay_complete` when the agent replays on resume (v2, or it advertises
   `acp.MetaResumeReplay`); without replay for a plain v1 agent, which must
   not replay. Checked on the raw frames.

Each turn is decoded by the chatstream ACP decoder and checked with the
chatstream conformance kit. The agent's stdio is recorded byte for byte by a
tap process.

## Design

See [DESIGN.md](DESIGN.md). It covers why JSON-RPC is hand-rolled rather than
built on `coder/acp-go-sdk`, v1/v2, the transport seam, and how this relates to
the client role in `harness/core/adapters/acp`.
