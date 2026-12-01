package delivery

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

var lookPath = exec.LookPath

// CLIConfig is the config of a "cli" destination: a command run once per
// delivery.
//
// The command gets the payload body on stdin. Its environment is NOT the
// delivering process's: only the EnvAllowlist variables are inherited, then Env
// ("NAME=value" sets a variable, a bare "NAME" passes it through from the
// process environment), then DELIVERY_DESTINATION, DELIVERY_SUBJECT_ID,
// DELIVERY_SUBJECT_REVISION and DELIVERY_MEDIA_TYPE. Its trimmed stdout is the
// delivery reference ("cli:<command>" if empty). WorkingDir expands $VAR and
// "~", and a relative one is anchored at the executor's BaseDir.
//
// TimeoutSeconds bounds one run (30 when unset). A failed run's error names
// its exit status; the command's stderr, which may echo credentials, is left
// out unless StderrInError is set (then at most 512 bytes of its first line).
type CLIConfig struct {
	Command        string      `json:"command"`
	Args           []string    `json:"args,omitempty"`
	Env            []string    `json:"env,omitempty"`
	WorkingDir     string      `json:"working_dir,omitempty"`
	TimeoutSeconds int         `json:"timeout_seconds,omitempty"`
	StderrInError  bool        `json:"stderr_in_error,omitempty"`
	Retry          RetryPolicy `json:"retry"`
}

// CLIExecutor delivers by running a command. BaseDir anchors a relative
// WorkingDir; empty means the working directory.
type CLIExecutor struct {
	BaseDir string
}

// DefaultRetry is 3 attempts, 500ms apart.
func (CLIExecutor) DefaultRetry() RetryPolicy { return RetryPolicy{MaxAttempts: 3, BackoffMS: 500} }

// Execute runs the command. Any failure of the command is retryable.
func (e CLIExecutor) Execute(ctx context.Context, destination Destination, payload Payload) (string, error) {
	cfg, err := DecodeConfig[CLIConfig](destination)
	if err != nil {
		return "", err
	}
	command := strings.TrimSpace(cfg.Command)
	if command == "" {
		return "", fmt.Errorf("cli destination %q missing command", destination.Name)
	}
	env, err := childEnv(cfg.Env)
	if err != nil {
		return "", fmt.Errorf("cli destination %q: %w", destination.Name, err)
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout(cfg.TimeoutSeconds))
	defer cancel()

	cmd := exec.CommandContext(callCtx, command, cfg.Args...)
	if wd := strings.TrimSpace(expandConfigValue(cfg.WorkingDir)); wd != "" {
		cmd.Dir = anchorPath(e.BaseDir, wd)
	}
	cmd.Env = append(env,
		"DELIVERY_DESTINATION="+destination.Name,
		"DELIVERY_SUBJECT_ID="+payload.Subject.ID,
		"DELIVERY_SUBJECT_REVISION="+payload.Subject.Revision,
		"DELIVERY_MEDIA_TYPE="+payload.MediaType,
	)
	cmd.Stdin = bytes.NewReader(payload.Body)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(err.Error())
		if callCtx.Err() == context.DeadlineExceeded {
			msg = "timed out"
		}
		if cfg.StderrInError {
			if line, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n"); line != "" {
				if len(line) > 512 {
					line = line[:512]
				}
				msg += ": " + line
			}
		}
		return "", Retryable(fmt.Errorf("cli command failed: %s", msg))
	}
	ref := strings.TrimSpace(stdout.String())
	if ref == "" {
		ref = "cli:" + command
	}
	return ref, nil
}

// Probe checks the command exists and the working directory, if set, is a
// directory.
func (e CLIExecutor) Probe(_ context.Context, destination Destination) (ProbeResult, error) {
	cfg, err := DecodeConfig[CLIConfig](destination)
	if err != nil {
		return ProbeResult{}, err
	}
	command := strings.TrimSpace(cfg.Command)
	if command == "" {
		return ProbeResult{}, fmt.Errorf("cli destination %q missing command", destination.Name)
	}
	resolved, msg, ok := resolveCommand(command)
	if !ok {
		return ProbeResult{Reachable: false, Message: msg}, nil
	}
	if wd := strings.TrimSpace(expandConfigValue(cfg.WorkingDir)); wd != "" {
		wd = anchorPath(e.BaseDir, wd)
		info, err := os.Stat(wd)
		if err != nil {
			return ProbeResult{Reachable: false, Message: "working_dir_missing:" + wd}, nil
		}
		if !info.IsDir() {
			return ProbeResult{Reachable: false, Message: "working_dir_not_dir:" + wd}, nil
		}
	}
	return ProbeResult{Reachable: true, Message: "cli_ready:" + resolved}, nil
}
