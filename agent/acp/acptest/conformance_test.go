package acptest_test

import (
	"os"
	"testing"

	"github.com/hollis-labs/libs/agent/acp/acptest"
)

func TestMain(m *testing.M) {
	acptest.Main()
	os.Exit(m.Run())
}

func TestEchoAgentClientConformance(t *testing.T) {
	acptest.RunClientConformance(t, acptest.EchoTarget(t.TempDir()))
}

// A v1 agent that does not advertise replay: step 6 resumes without
// replayFrom and requires no replay.
func TestEchoV1AgentClientConformance(t *testing.T) {
	acptest.RunClientConformance(t, acptest.EchoV1Target(t.TempDir()))
}
