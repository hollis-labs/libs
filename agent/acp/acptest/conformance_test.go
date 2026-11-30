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
