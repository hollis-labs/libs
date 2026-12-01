package acptest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"

	acp "github.com/hollis-labs/libs/agent/acp"
)

// The environment Main reads in a re-executed test binary.
const (
	envRole    = "ACPTEST_ROLE"     // "echo", "echo-v1" or "tap"
	envStore   = "ACPTEST_STORE"    // echo: the session directory
	envTapArgv = "ACPTEST_TAP_ARGV" // tap: JSON argv of the agent to run
	envTapDir  = "ACPTEST_TAP_DIR"  // tap: where in.ndjson and out.ndjson go
	envTapEnv  = "ACPTEST_TAP_ENV"  // tap: JSON list of KEY=value added to the agent's environment
)

// Tap file names: what the client wrote to the agent, and what the agent wrote
// back, byte for byte.
const (
	TapIn  = "in.ndjson"
	TapOut = "out.ndjson"
)

var mainCalled atomic.Bool

// Main lets a test binary stand in for the processes the conformance harness
// runs: the echo agent and the tap that records an agent's stdio. Call it
// first in TestMain. In an ordinary test run it returns at once; in a
// re-executed child it serves and exits.
//
//	func TestMain(m *testing.M) {
//		acptest.Main()
//		os.Exit(m.Run())
//	}
func Main() {
	mainCalled.Store(true)
	switch os.Getenv(envRole) {
	case "":
		return
	case "echo":
		err := NewEchoServer(os.Getenv(envStore)).Serve(context.Background(), acp.NewStdioTransport(os.Stdin, os.Stdout))
		exit(err)
	case "echo-v1":
		err := NewEchoServerV1(os.Getenv(envStore)).Serve(context.Background(), acp.NewStdioTransport(os.Stdin, os.Stdout))
		exit(err)
	case "tap":
		os.Exit(tap())
	default:
		exit(fmt.Errorf("acptest: unknown role %q", os.Getenv(envRole)))
	}
}

func exit(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// EchoCommand is the argv and environment that run the echo agent over store
// from this test binary (which must call Main).
func EchoCommand(store string) (argv, env []string) {
	return []string{testBinary()}, []string{envRole + "=echo", envStore + "=" + store}
}

// EchoV1Command is EchoCommand for the strict v1 echo agent (NewEchoServerV1).
func EchoV1Command(store string) (argv, env []string) {
	return []string{testBinary()}, []string{envRole + "=echo-v1", envStore + "=" + store}
}

func testBinary() string {
	exe, err := os.Executable()
	if err != nil {
		return os.Args[0]
	}
	return exe
}

// tapCommand wraps argv in the tap: the client runs the test binary, which
// runs argv and records both directions under dir.
func tapCommand(argv, agentEnv []string, dir string) (string, []string, error) {
	a, err := json.Marshal(argv)
	if err != nil {
		return "", nil, err
	}
	e, err := json.Marshal(agentEnv)
	if err != nil {
		return "", nil, err
	}
	return testBinary(), []string{envRole + "=tap", envTapArgv + "=" + string(a), envTapEnv + "=" + string(e), envTapDir + "=" + dir}, nil
}

// agentEnviron is the tap's environment without its own variables, plus the
// agent's.
func agentEnviron() ([]string, error) {
	var extra []string
	if err := json.Unmarshal([]byte(os.Getenv(envTapEnv)), &extra); err != nil {
		return nil, err
	}
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "ACPTEST_") {
			env = append(env, kv)
		}
	}
	return append(env, extra...), nil
}

// tap runs the agent named in the environment with stdio passed through and
// copied to the tap files. Each direction is written to its file before it is
// passed on, so a frame the far side has seen is already in the file. It exits
// with the agent's status; killing the tap closes the agent's stdin.
func tap() int {
	var argv []string
	if err := json.Unmarshal([]byte(os.Getenv(envTapArgv)), &argv); err != nil || len(argv) == 0 {
		fmt.Fprintln(os.Stderr, "acptest tap: bad argv:", err)
		return 2
	}
	dir := os.Getenv(envTapDir)
	in, err := os.OpenFile(filepath.Join(dir, TapIn), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintln(os.Stderr, "acptest tap:", err)
		return 2
	}
	out, err := os.OpenFile(filepath.Join(dir, TapOut), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintln(os.Stderr, "acptest tap:", err)
		return 2
	}
	cmd := exec.Command(argv[0], argv[1:]...) //nolint:gosec // the test's own agent command
	cmd.Stderr = os.Stderr
	if cmd.Env, err = agentEnviron(); err != nil {
		fmt.Fprintln(os.Stderr, "acptest tap: bad env:", err)
		return 2
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		fmt.Fprintln(os.Stderr, "acptest tap:", err)
		return 2
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		fmt.Fprintln(os.Stderr, "acptest tap:", err)
		return 2
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "acptest tap:", err)
		return 2
	}
	go func() {
		_, _ = io.Copy(io.MultiWriter(in, stdin), os.Stdin)
		_ = stdin.Close()
	}()
	_, _ = io.Copy(io.MultiWriter(out, os.Stdout), stdout)
	err = cmd.Wait()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	if err != nil {
		return 2
	}
	return 0
}
