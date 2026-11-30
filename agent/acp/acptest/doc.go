// Package acptest holds test helpers for ACP agents.
//
// [EchoAgent] is a fake agent on acp.Server that keeps its sessions on disk,
// so a new process over the same directory can load or resume a session an
// earlier one created. [Main] lets a test binary run it, and a tap that
// records an agent's stdio, as child processes:
//
//	func TestMain(m *testing.M) {
//		acptest.Main()
//		os.Exit(m.Run())
//	}
package acptest
