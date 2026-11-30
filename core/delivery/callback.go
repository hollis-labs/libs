package delivery

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CallbackConfig is the config of a "callback" destination: a JSON POST to
// Target that wakes whoever listens there.
//
// The request body is {"generator": Generator, "subject": {...}, "metadata":
// {...}}; the payload body is not sent. Generator is an opaque tag, forwarded
// byte for byte and never interpreted. Callback delivery is meant to run from
// an asynchronous queue, so Probe validates config only and never dials out.
type CallbackConfig struct {
	Target    string      `json:"target"`
	Generator string      `json:"generator"`
	Retry     RetryPolicy `json:"retry"`
}

// CallbackExecutor delivers callbacks. Client nil means http.DefaultClient.
type CallbackExecutor struct {
	Client *http.Client
}

// DefaultRetry is 3 attempts, 500ms apart.
func (CallbackExecutor) DefaultRetry() RetryPolicy {
	return RetryPolicy{MaxAttempts: 3, BackoffMS: 500}
}

type callbackBody struct {
	Generator string            `json:"generator"`
	Subject   Subject           `json:"subject"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

// Execute posts the callback. 429 and 5xx answers and transport errors are
// retryable. The reference is "callback:<target>".
func (e CallbackExecutor) Execute(ctx context.Context, destination Destination, payload Payload) (string, error) {
	cfg, err := DecodeConfig[CallbackConfig](destination)
	if err != nil {
		return "", err
	}
	target := strings.TrimSpace(cfg.Target)
	if target == "" {
		return "", fmt.Errorf("callback destination %q missing target", destination.Name)
	}
	if strings.TrimSpace(cfg.Generator) == "" {
		return "", fmt.Errorf("callback destination %q missing generator", destination.Name)
	}
	bodyJSON, err := json.Marshal(callbackBody{
		Generator: cfg.Generator,
		Subject:   payload.Subject,
		Metadata:  payload.Metadata,
	})
	if err != nil {
		return "", fmt.Errorf("encode callback payload: %w", err)
	}

	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, target, bytes.NewReader(bodyJSON))
	if err != nil {
		return "", fmt.Errorf("build callback request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", Retryable(fmt.Errorf("callback request failed: %w", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err := fmt.Errorf("callback request failed: status %d", resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			return "", Retryable(err)
		}
		return "", err
	}
	return "callback:" + target, nil
}

// Probe validates the config without any network I/O.
func (CallbackExecutor) Probe(_ context.Context, destination Destination) (ProbeResult, error) {
	cfg, err := DecodeConfig[CallbackConfig](destination)
	if err != nil {
		return ProbeResult{}, err
	}
	target := strings.TrimSpace(cfg.Target)
	if target == "" {
		return ProbeResult{}, fmt.Errorf("callback destination %q missing target", destination.Name)
	}
	u, err := url.Parse(target)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ProbeResult{Reachable: false, Message: "invalid_target:" + target}, nil
	}
	if strings.TrimSpace(cfg.Generator) == "" {
		return ProbeResult{Reachable: false, Message: "missing_generator"}, nil
	}
	return ProbeResult{Reachable: true, Message: "config_valid:" + target}, nil
}
