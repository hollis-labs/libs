package deliverymcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/hollis-labs/libs/core/delivery"
	mcpclient "github.com/hollis-labs/libs/mcp/plugin-mcp/go-mcp/client"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Kind is the destination kind this executor is meant to be registered under.
const Kind = "mcp"

// Config is the config of an "mcp" destination.
//
// Transport is "stdio" (the default: Command and Args are spawned, Env is
// appended to the inherited environment as KEY=VALUE entries) or "http"
// (streamable HTTP to BaseURL, with Headers on every request). Tool is
// required. Arguments is rendered with delivery.RenderTemplate and must
// render to an object.
type Config struct {
	Transport      string               `json:"transport,omitempty"`
	Command        string               `json:"command,omitempty"`
	Args           []string             `json:"args,omitempty"`
	Env            []string             `json:"env,omitempty"`
	BaseURL        string               `json:"base_url,omitempty"`
	Headers        map[string]string    `json:"headers,omitempty"`
	Tool           string               `json:"tool"`
	TimeoutSeconds int                  `json:"timeout_seconds,omitempty"`
	Arguments      map[string]any       `json:"arguments,omitempty"`
	Retry          delivery.RetryPolicy `json:"retry"`
}

// Executor delivers by calling an MCP tool. ClientName and ClientVersion are
// the identity sent in the MCP handshake; empty means "delivery-mcp" and "0".
// Each delivery opens and closes its own connection.
type Executor struct {
	ClientName    string
	ClientVersion string
}

var _ delivery.Executor = Executor{}

// DefaultRetry is 3 attempts, 500ms apart.
func (Executor) DefaultRetry() delivery.RetryPolicy {
	return delivery.RetryPolicy{MaxAttempts: 3, BackoffMS: 500}
}

func (e Executor) pool() *mcpclient.Pool {
	name, version := e.ClientName, e.ClientVersion
	if name == "" {
		name = "delivery-mcp"
	}
	if version == "" {
		version = "0"
	}
	// core/delivery owns retrying; the client must not retry on its own.
	return mcpclient.NewPool(mcpclient.WithIdentity(name, version), mcpclient.WithRetries(0))
}

// serverConfig maps cfg onto the client's server config. The error text is
// the bare complaint; callers prefix the destination name.
func serverConfig(cfg Config) (mcpclient.ServerConfig, string, error) {
	switch transport := strings.TrimSpace(cfg.Transport); transport {
	case "", "stdio":
		command := strings.TrimSpace(cfg.Command)
		if command == "" {
			return mcpclient.ServerConfig{}, "", errors.New("missing command")
		}
		return mcpclient.ServerConfig{
			Transport: "stdio",
			Command:   command,
			Args:      cfg.Args,
			Env:       envMap(cfg.Env),
		}, command, nil
	case "http":
		baseURL := strings.TrimSpace(cfg.BaseURL)
		if baseURL == "" {
			return mcpclient.ServerConfig{}, "", errors.New("missing base_url for http transport")
		}
		return mcpclient.ServerConfig{
			Transport: "http",
			URL:       baseURL,
			Headers:   cfg.Headers,
		}, baseURL, nil
	default:
		return mcpclient.ServerConfig{}, "", fmt.Errorf("unsupported mcp transport %q", transport)
	}
}

func envMap(entries []string) map[string]string {
	if len(entries) == 0 {
		return nil
	}
	out := make(map[string]string, len(entries))
	for _, kv := range entries {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			continue
		}
		out[k] = v
	}
	return out
}

const serverName = "destination"

// Execute calls the configured tool once. Connection and call failures are
// retryable. The reference is "mcp:<tool>:<first text content>" ("ok" when
// the result has no text).
func (e Executor) Execute(ctx context.Context, destination delivery.Destination, payload delivery.Payload) (string, error) {
	cfg, err := delivery.DecodeConfig[Config](destination)
	if err != nil {
		return "", err
	}
	sc, _, err := serverConfig(cfg)
	if err != nil {
		return "", fmt.Errorf("mcp destination %q %w", destination.Name, err)
	}
	toolName := strings.TrimSpace(cfg.Tool)
	if toolName == "" {
		return "", fmt.Errorf("mcp destination %q missing tool", destination.Name)
	}
	args := map[string]any{}
	if cfg.Arguments != nil {
		rendered, err := delivery.RenderTemplate(cfg.Arguments, delivery.NewTemplateData(destination, payload))
		if err != nil {
			return "", fmt.Errorf("mcp destination %q: %w", destination.Name, err)
		}
		m, ok := rendered.(map[string]any)
		if !ok {
			return "", fmt.Errorf("mcp destination %q: arguments must render to an object", destination.Name)
		}
		args = m
	}

	timeout := time.Duration(max(cfg.TimeoutSeconds, 30)) * time.Second
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	pool := e.pool()
	defer pool.Close()
	if err := pool.Register(serverName, sc); err != nil {
		return "", fmt.Errorf("mcp destination %q: %w", destination.Name, err)
	}
	result, _, err := pool.CallTool(callCtx, serverName, toolName, args)
	if err != nil {
		return "", delivery.Retryable(fmt.Errorf("call mcp tool %q: %w", toolName, err))
	}
	return "mcp:" + toolName + ":" + firstToolResultText(result), nil
}

// Probe connects to the server and pings it, within at most five seconds.
// For stdio it first checks the command exists.
func (e Executor) Probe(ctx context.Context, destination delivery.Destination) (delivery.ProbeResult, error) {
	cfg, err := delivery.DecodeConfig[Config](destination)
	if err != nil {
		return delivery.ProbeResult{}, err
	}
	sc, target, err := serverConfig(cfg)
	if err != nil {
		return delivery.ProbeResult{}, fmt.Errorf("mcp destination %q %w", destination.Name, err)
	}
	if sc.Transport == "stdio" {
		if strings.ContainsRune(target, filepath.Separator) {
			if _, err := os.Stat(target); err != nil {
				return delivery.ProbeResult{Reachable: false, Message: "command_missing:" + target}, nil
			}
		} else {
			path, err := exec.LookPath(target)
			if err != nil {
				return delivery.ProbeResult{Reachable: false, Message: "command_not_found:" + target}, nil
			}
			sc.Command, target = path, path
		}
	}
	timeout := time.Duration(max(cfg.TimeoutSeconds, 30)) * time.Second
	callCtx, cancel := context.WithTimeout(ctx, min(timeout, 5*time.Second))
	defer cancel()

	pool := e.pool()
	defer pool.Close()
	if err := pool.Register(serverName, sc); err != nil {
		return delivery.ProbeResult{}, fmt.Errorf("mcp destination %q: %w", destination.Name, err)
	}
	client, err := pool.Get(serverName)
	if err != nil {
		return delivery.ProbeResult{}, fmt.Errorf("mcp destination %q: %w", destination.Name, err)
	}
	if err := client.Ping(callCtx); err != nil {
		return delivery.ProbeResult{Reachable: false, Message: "connect_failed:" + err.Error()}, nil
	}
	return delivery.ProbeResult{Reachable: true, Message: "mcp_ready:" + target}, nil
}

func firstToolResultText(result *mcpsdk.CallToolResult) string {
	if result == nil {
		return "ok"
	}
	for _, item := range result.Content {
		if text, ok := item.(*mcpsdk.TextContent); ok {
			return strings.TrimSpace(text.Text)
		}
	}
	return "ok"
}
