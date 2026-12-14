package agentdir

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/hollis-labs/libs/mesh/core/agentdef"
)

type Kind string

const (
	Stable   Kind = "stable"
	Task     Kind = "task"
	Embedded Kind = "embedded"
)

type Lifetime string

const (
	OnDemand     Lifetime = "on-demand"
	UntilTaskEnd Lifetime = "until-task-end"
	Application  Lifetime = "application"
)

// Profile is host policy, separate from agentdef's portable continuity policy.
// A task ID names one task; an application ID scopes an embedded operative.
type Profile struct {
	Kind          Kind        `yaml:"kind" json:"kind"`
	Lifetime      Lifetime    `yaml:"lifetime" json:"lifetime"`
	SeatID        string      `yaml:"seat_id,omitempty" json:"seat_id,omitempty"`
	TaskID        string      `yaml:"task_id,omitempty" json:"task_id,omitempty"`
	ApplicationID string      `yaml:"application_id,omitempty" json:"application_id,omitempty"`
	Runtime       Runtime     `yaml:"runtime,omitempty" json:"runtime,omitempty"`
	Permissions   Permissions `yaml:"permissions,omitempty" json:"permissions,omitempty"`
	Identity      *Identity   `yaml:"identity,omitempty" json:"identity,omitempty"`
}

// Identity binds a host to messaging identity, separately from execution auth.
type Identity struct {
	// Tether is an existing msg://agent/<instance>/<id> URN, or "auto" to
	// register/reuse an identity. Empty disables the Tether integration.
	Tether string `yaml:"tether,omitempty" json:"tether,omitempty"`
}

// Runtime specifies provider and turn limits. Zero values use host defaults.
type Runtime struct {
	Provider        string `yaml:"provider,omitempty" json:"provider,omitempty"`
	Model           string `yaml:"model,omitempty" json:"model,omitempty"`
	MaxOutputTokens int    `yaml:"max_output_tokens,omitempty" json:"max_output_tokens,omitempty"`
	// MaxSteps is an optional working limit. Zero leaves it unset.
	MaxSteps        int `yaml:"max_steps,omitempty" json:"max_steps,omitempty"`
	ContextWindow   int `yaml:"context_window,omitempty" json:"context_window,omitempty"`
	ToolConcurrency int `yaml:"tool_concurrency,omitempty" json:"tool_concurrency,omitempty"`
	// SubtaskLimit is how many subtasks the host runs at once, per kind, as
	// the host defines it; zero uses the host's default and the host may cap
	// it.
	SubtaskLimit int `yaml:"subtask_limit,omitempty" json:"subtask_limit,omitempty"`
	// TurnTokenBudget is a token ceiling one turn shares with the subtasks it
	// starts; zero is unlimited.
	TurnTokenBudget int `yaml:"turn_token_budget,omitempty" json:"turn_token_budget,omitempty"`
	// SubtaskResultCap is the size cap, in tokens, on the result a subtask
	// hands back; zero uses the host's default; the host may clamp it.
	SubtaskResultCap int `yaml:"subtask_result_cap,omitempty" json:"subtask_result_cap,omitempty"`
	// CompactAt is the request size, in tokens, at which the host compacts
	// the conversation; zero uses the host's default.
	CompactAt int `yaml:"compact_at,omitempty" json:"compact_at,omitempty"`
	// CompactKeepTokens is about how much of the end of the conversation a
	// compaction keeps whole, in tokens; zero uses the host's default.
	CompactKeepTokens int `yaml:"compact_keep_tokens,omitempty" json:"compact_keep_tokens,omitempty"`
	// CompactPrompt replaces the host's prompt for writing a compaction
	// summary; empty uses the host's default.
	CompactPrompt string `yaml:"compact_prompt,omitempty" json:"compact_prompt,omitempty"`
	// CompactInputTokens bounds what one compaction summary call is sent, in
	// tokens; zero uses the host's default.
	CompactInputTokens int `yaml:"compact_input_tokens,omitempty" json:"compact_input_tokens,omitempty"`
	// IdleTimeout is how long a model stream may go without any event before
	// the host gives up on it, as a Go duration ("90s", "5m"); empty uses
	// the host's default. Use IdleTimeoutDuration to read it.
	IdleTimeout string `yaml:"idle_timeout,omitempty" json:"idle_timeout,omitempty"`
	// Timeout fields below use whole seconds. AskWait uses Go duration syntax.
	BashTimeout             int    `yaml:"bash_timeout,omitempty" json:"bash_timeout,omitempty"`
	BashMaxTimeout          int    `yaml:"bash_max_timeout,omitempty" json:"bash_max_timeout,omitempty"`
	MCPCallTimeout          int    `yaml:"mcp_call_timeout,omitempty" json:"mcp_call_timeout,omitempty"`
	MCPListTimeout          int    `yaml:"mcp_list_timeout,omitempty" json:"mcp_list_timeout,omitempty"`
	HookTimeout             int    `yaml:"hook_timeout,omitempty" json:"hook_timeout,omitempty"`
	MCPMaxResponseBytes     int    `yaml:"mcp_max_response_bytes,omitempty" json:"mcp_max_response_bytes,omitempty"`
	MaxOutputTokensFallback int    `yaml:"max_output_tokens_fallback,omitempty" json:"max_output_tokens_fallback,omitempty"`
	RateLimitTPM            int    `yaml:"rate_limit_tpm,omitempty" json:"rate_limit_tpm,omitempty"`
	SubtaskLimitMax         int    `yaml:"subtask_limit_max,omitempty" json:"subtask_limit_max,omitempty"`
	AskWait                 string `yaml:"ask_wait,omitempty" json:"ask_wait,omitempty"`
	// Env supplies literal variables to explicitly approved shell commands.
	Env map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
	// CacheTTL is the requested prompt-cache lifetime: empty uses the
	// provider default, or explicitly "5m" or "1h".
	CacheTTL string `yaml:"cache_ttl,omitempty" json:"cache_ttl,omitempty"`
	// DailyTokenBudget caps agent token usage per UTC day; zero means no cap.
	DailyTokenBudget int `yaml:"daily_token_budget,omitempty" json:"daily_token_budget,omitempty"`
}

// Permissions specifies the host's permission mode.
type Permissions struct {
	Mode string `yaml:"mode,omitempty" json:"mode,omitempty"`
}

var ErrProfile = errors.New("agentdir: invalid host profile")

func (p Profile) Validate(def *agentdef.Definition) error {
	if def == nil {
		return fmt.Errorf("%w: definition required", ErrProfile)
	}
	switch p.Kind {
	case Stable:
		if p.Lifetime != OnDemand || strings.TrimSpace(p.SeatID) == "" || p.TaskID != "" || p.ApplicationID != "" || def.Continuity.Mode != agentdef.Durable {
			return fmt.Errorf("%w: stable requires durable continuity, on-demand lifetime and seat_id only", ErrProfile)
		}
	case Task:
		if p.Lifetime != UntilTaskEnd || strings.TrimSpace(p.TaskID) == "" || p.SeatID != "" || p.ApplicationID != "" || def.Continuity.Mode != agentdef.Durable {
			return fmt.Errorf("%w: task requires durable continuity, until-task-end lifetime and task_id only", ErrProfile)
		}
	case Embedded:
		if p.Lifetime != Application || strings.TrimSpace(p.ApplicationID) == "" || p.SeatID != "" || p.TaskID != "" {
			return fmt.Errorf("%w: embedded requires application lifetime and application_id only", ErrProfile)
		}
	default:
		return fmt.Errorf("%w: unsupported kind %q", ErrProfile, p.Kind)
	}
	if p.Identity != nil && p.Identity.Tether != "" && p.Identity.Tether != "auto" {
		raw := p.Identity.Tether
		u, err := url.Parse(raw)
		valid := err == nil && u.Scheme == "msg" && u.Host == "agent" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && u.RawPath == "" && !strings.ContainsAny(raw, " \t\r\n")
		if valid {
			parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
			valid = len(parts) == 2 && parts[0] != "" && parts[1] != ""
		}
		if !valid {
			return fmt.Errorf("%w: identity.tether must be an agent URN or auto", ErrProfile)
		}
	}
	switch p.Runtime.Provider {
	case "", "anthropic", "openai":
	default:
		return fmt.Errorf("%w: unsupported provider %q", ErrProfile, p.Runtime.Provider)
	}
	if p.Runtime.MaxOutputTokens < 0 || p.Runtime.MaxSteps < 0 || p.Runtime.ContextWindow < 0 || p.Runtime.ToolConcurrency < 0 ||
		p.Runtime.SubtaskLimit < 0 || p.Runtime.TurnTokenBudget < 0 || p.Runtime.SubtaskResultCap < 0 ||
		p.Runtime.CompactAt < 0 || p.Runtime.CompactKeepTokens < 0 || p.Runtime.CompactInputTokens < 0 {
		return fmt.Errorf("%w: runtime limits must be nonnegative", ErrProfile)
	}
	if err := p.Runtime.ValidateCaps(); err != nil {
		return fmt.Errorf("%w: %w", ErrProfile, err)
	}
	if p.Runtime.DailyTokenBudget < 0 {
		return fmt.Errorf("%w: runtime.daily_token_budget must be nonnegative", ErrProfile)
	}
	switch p.Runtime.CacheTTL {
	case "", "5m", "1h":
	default:
		return fmt.Errorf("%w: runtime.cache_ttl must be empty, 5m or 1h", ErrProfile)
	}
	if _, err := p.Runtime.IdleTimeoutDuration(); err != nil {
		return fmt.Errorf("%w: %w", ErrProfile, err)
	}
	if strings.ContainsRune(p.Runtime.CompactPrompt, 0) {
		return fmt.Errorf("%w: runtime.compact_prompt contains a NUL byte", ErrProfile)
	}
	if r := p.Runtime; r.CompactAt > 0 && r.CompactKeepTokens >= r.CompactAt {
		return fmt.Errorf("%w: runtime.compact_keep_tokens must be smaller than compact_at", ErrProfile)
	}
	if r := p.Runtime; r.CompactAt > 0 && r.ContextWindow > 0 && r.CompactAt > r.ContextWindow {
		return fmt.Errorf("%w: runtime.compact_at must not exceed context_window", ErrProfile)
	}
	for name, value := range p.Runtime.Env {
		if !validEnvName(name) || strings.ContainsRune(value, 0) {
			return fmt.Errorf("%w: invalid runtime.env entry %q", ErrProfile, name)
		}
	}

	switch p.Permissions.Mode {
	case "", "default", "accept-edits", "plan", "yolo":
	default:
		return fmt.Errorf("%w: unsupported permission mode %q", ErrProfile, p.Permissions.Mode)
	}
	return nil
}

func validEnvName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// IdleTimeoutDuration parses runtime.idle_timeout: zero when it is empty,
// an error when it is not a positive Go duration.
func (r Runtime) IdleTimeoutDuration() (time.Duration, error) {
	if r.IdleTimeout == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(r.IdleTimeout)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("runtime.idle_timeout %q must be a positive duration such as \"90s\"", r.IdleTimeout)
	}
	return d, nil
}

// ValidateCaps checks optional limits without imposing host defaults.
func (r Runtime) ValidateCaps() error {
	for _, n := range []int{r.BashTimeout, r.BashMaxTimeout, r.MCPCallTimeout, r.MCPListTimeout, r.HookTimeout} {
		if n < 0 || int64(n) > int64((1<<63-1)/time.Second) {
			return fmt.Errorf("runtime timeouts must be nonnegative seconds within duration range")
		}
	}
	if r.MCPMaxResponseBytes < 0 || r.MaxOutputTokensFallback < 0 || r.RateLimitTPM < 0 || r.SubtaskLimitMax < 0 {
		return fmt.Errorf("runtime limits must be nonnegative")
	}
	_, err := r.AskWaitDuration()
	return err
}

// AskWaitDuration returns the host's wait duration, or zero if omitted.
func (r Runtime) AskWaitDuration() (time.Duration, error) {
	if r.AskWait == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(r.AskWait)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("runtime.ask_wait must be a positive duration")
	}
	return d, nil
}
