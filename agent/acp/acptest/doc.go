// Package acptest is the conformance kit for ACP agents.
//
// [RunClientConformance] drives any agent command over stdio with the libs
// ACP client role (harness/core/adapters/acp) and decodes every turn with the
// chatstream ACP decoder: a new session with cwd and mcpServers, a turn with
// one permission request, a cancelled turn, a killed process, and a resume in a
// new process (session/load, then session/resume, with replayFrom when the
// agent replays on resume and without it for a plain v1 agent). A tap
// process records the agent's stdio byte for byte, so the checks read the wire
// itself, not the client's view of it.
//
// [EchoAgent] is a fake agent on acp.Server that keeps its sessions on disk,
// and [Main] lets a test binary run it and the tap as child processes:
//
//	func TestMain(m *testing.M) {
//		acptest.Main()
//		os.Exit(m.Run())
//	}
//
//	func TestMyAgent(t *testing.T) {
//		acptest.RunClientConformance(t, acptest.Target{
//			Command:          []string{"my-agent", "acp"},
//			PermissionPrompt: "a turn that asks for permission once",
//			LongPrompt:       "a turn that runs until cancelled",
//		})
//	}
package acptest
