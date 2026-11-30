package acp

import (
	"errors"
	"os"
	"os/exec"
)

// Process is an agent child process speaking ACP over its stdio. It is the
// stdio Transport for the client role: frames go to the child's stdin and come
// from its stdout. The child's stderr is whatever the caller set on Cmd.
type Process struct {
	Transport
	Cmd *exec.Cmd
}

// StartProcess starts cmd and connects to its stdio. The parent owns the read
// end of stdout, so a frame the child writes just before it exits is still
// read. Close the Transport to close the child's stdin; then call Wait.
func StartProcess(cmd *exec.Cmd) (*Process, error) {
	if cmd.Stdin != nil || cmd.Stdout != nil {
		return nil, errors.New("acp: StartProcess sets Stdin and Stdout itself")
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = w
	if err := cmd.Start(); err != nil {
		_ = r.Close()
		_ = w.Close()
		return nil, err
	}
	_ = w.Close()
	return &Process{Transport: NewStdioTransport(r, stdin), Cmd: cmd}, nil
}

// Wait waits for the child to exit.
func (p *Process) Wait() error { return p.Cmd.Wait() }
