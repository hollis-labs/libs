package delivery

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// APIConfig is the config of an "api" destination: an HTTP request to
// BaseURL+Path.
//
// With Body unset, the request body is the payload body and Content-Type is
// the payload's media type. With Body set, Body is rendered as a template (see
// RenderTemplate) and sent as JSON. BaseURL, Path and header values expand
// $VAR references from the environment. The basic-auth password is read from
// the environment variable BasicAuthPasswordEnv names, never from config.
//
// HealthPath, when set, makes Probe also GET BaseURL+HealthPath and require a
// 2xx answer; otherwise Probe only dials the host.
//
// Expanded values may be credentials, so the URL in the receipt reference,
// errors and probe messages is the configured text when it names a $VAR (else
// the URL), without user info and with every query value replaced.
// TimeoutSeconds bounds one request (30 when unset).
type APIConfig struct {
	BaseURL              string            `json:"base_url"`
	Path                 string            `json:"path,omitempty"`
	Method               string            `json:"method,omitempty"`
	Headers              map[string]string `json:"headers,omitempty"`
	TimeoutSeconds       int               `json:"timeout_seconds,omitempty"`
	BasicAuthUsername    string            `json:"basic_auth_username,omitempty"`
	BasicAuthPasswordEnv string            `json:"basic_auth_password_env,omitempty"`
	Body                 map[string]any    `json:"body,omitempty"`
	HealthPath           string            `json:"health_path,omitempty"`
	Retry                RetryPolicy       `json:"retry"`
}

// APIExecutor delivers over HTTP. Client nil means http.DefaultClient.
type APIExecutor struct {
	Client *http.Client
}

// DefaultRetry is 3 attempts, 500ms apart.
func (APIExecutor) DefaultRetry() RetryPolicy { return RetryPolicy{MaxAttempts: 3, BackoffMS: 500} }

func (e APIExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}
	return http.DefaultClient
}

// Execute sends the request. 429 and 5xx answers and transport errors are
// retryable; other non-2xx answers are not. The reference is
// "api:<METHOD>:<url>".
func (e APIExecutor) Execute(ctx context.Context, destination Destination, payload Payload) (string, error) {
	cfg, err := DecodeConfig[APIConfig](destination)
	if err != nil {
		return "", err
	}
	baseURL := strings.TrimRight(expandConfigValue(cfg.BaseURL), "/")
	if baseURL == "" {
		return "", fmt.Errorf("api destination %q missing base_url", destination.Name)
	}
	method := strings.ToUpper(strings.TrimSpace(cfg.Method))
	if method == "" {
		method = http.MethodPost
	}
	path := expandConfigValue(cfg.Path)
	shown := displayURL(strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")+strings.TrimSpace(cfg.Path), baseURL+path)

	body := payload.Body
	contentType := strings.TrimSpace(payload.MediaType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if cfg.Body != nil {
		rendered, err := RenderTemplate(cfg.Body, NewTemplateData(destination, payload))
		if err != nil {
			return "", fmt.Errorf("render api body: %w", err)
		}
		body, err = json.Marshal(rendered)
		if err != nil {
			return "", fmt.Errorf("encode api body: %w", err)
		}
		contentType = "application/json"
	}

	callCtx, cancel := context.WithTimeout(ctx, callTimeout(cfg.TimeoutSeconds))
	defer cancel()

	req, err := http.NewRequestWithContext(callCtx, method, baseURL+path, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build api request for %s: invalid method or url", shown)
	}
	req.Header.Set("Content-Type", contentType)
	for key, value := range cfg.Headers {
		req.Header.Set(key, expandConfigValue(value))
	}
	if user := expandConfigValue(cfg.BasicAuthUsername); user != "" {
		password := ""
		if envName := strings.TrimSpace(cfg.BasicAuthPasswordEnv); envName != "" {
			password = os.Getenv(envName)
		}
		req.SetBasicAuth(user, password)
	}

	resp, err := e.client().Do(req)
	if err != nil {
		return "", Retryable(fmt.Errorf("api request failed: %w", redactTransportError(err, shown)))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err := fmt.Errorf("api request failed: status %d", resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			return "", Retryable(err)
		}
		return "", err
	}
	return "api:" + method + ":" + shown, nil
}

// Probe dials the host and, with HealthPath set, checks it answers 2xx.
func (e APIExecutor) Probe(ctx context.Context, destination Destination) (ProbeResult, error) {
	cfg, err := DecodeConfig[APIConfig](destination)
	if err != nil {
		return ProbeResult{}, err
	}
	baseURL := strings.TrimRight(expandConfigValue(cfg.BaseURL), "/")
	if baseURL == "" {
		return ProbeResult{}, fmt.Errorf("api destination %q missing base_url", destination.Name)
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return ProbeResult{}, fmt.Errorf("parse base_url %s: invalid url", displayURL(cfg.BaseURL, baseURL))
	}
	callCtx, cancel := context.WithTimeout(ctx, min(callTimeout(cfg.TimeoutSeconds), 5*time.Second))
	defer cancel()

	hostPort := u.Host
	if u.Port() == "" {
		switch u.Scheme {
		case "https":
			hostPort = net.JoinHostPort(u.Hostname(), "443")
		default:
			hostPort = net.JoinHostPort(u.Hostname(), "80")
		}
	}
	conn, err := (&net.Dialer{}).DialContext(callCtx, "tcp", hostPort)
	if err != nil {
		return ProbeResult{Reachable: false, Message: "tcp_unreachable:" + err.Error()}, nil
	}
	_ = conn.Close()

	healthPath := expandConfigValue(cfg.HealthPath)
	shown := displayURL(strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")+strings.TrimSpace(cfg.HealthPath), baseURL+healthPath)
	if healthPath == "" {
		return ProbeResult{Reachable: true, Message: "tcp_ready:" + hostPort}, nil
	}
	healthReq, err := http.NewRequestWithContext(callCtx, http.MethodGet, baseURL+healthPath, nil)
	if err != nil {
		return ProbeResult{Reachable: true, Message: "tcp_ready:" + hostPort}, nil
	}
	resp, err := e.client().Do(healthReq)
	if err != nil {
		return ProbeResult{Reachable: false, Message: "health_check_failed:" + redactTransportError(err, shown).Error()}, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ProbeResult{Reachable: false, Message: fmt.Sprintf("health_status:%d", resp.StatusCode)}, nil
	}
	return ProbeResult{Reachable: true, Message: "api_ready:" + shown}, nil
}
