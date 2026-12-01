package contracts

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// LaunchProfileSchema is the wire schema name. Catalogs that store launch
// profiles (as a JSON Schema named launch_profile/2) mirror this type, so hosts
// can read, layer and resolve profiles without importing a catalog.
const LaunchProfileSchema = "launch_profile/2"

// Permission modes, the common vocabulary across harnesses. It is
// libs/security/policy/permission's set plus auto. Adapters map each mode to
// their harness's native spelling (for example Claude Code's acceptEdits or
// bypassPermissions).
const (
	PermissionDefault     = "default"
	PermissionAcceptEdits = "accept-edits"
	PermissionPlan        = "plan"
	PermissionAuto        = "auto"
	PermissionYolo        = "yolo"
)

// Model tiers. A profile names a tier, a model, or both (the name wins).
const (
	TierFast     = "fast"
	TierStandard = "standard"
	TierMax      = "max"
	TierCreative = "creative"
)

// LaunchProfile is the common launch profile: the runtime choices made when an
// agent is launched, never part of the agent's definition. App- and
// harness-specific settings go in Extensions, keyed by owner (for example
// "nanite", "exo", "seat", "claude"). A profile grants nothing and launches
// nothing; hosts resolve it and enforce what they can.
type LaunchProfile struct {
	Schema     string                       `json:"schema" yaml:"schema"`
	ID         string                       `json:"id" yaml:"id"`
	Name       string                       `json:"name" yaml:"name"`
	Summary    string                       `json:"summary,omitempty" yaml:"summary,omitempty"`
	Owner      string                       `json:"owner,omitempty" yaml:"owner,omitempty"`
	Extends    []string                     `json:"extends,omitempty" yaml:"extends,omitempty"` // profile ids, ordered; later and child win
	Harness    *LaunchHarness               `json:"harness,omitempty" yaml:"harness,omitempty"`
	Model      *LaunchModel                 `json:"model,omitempty" yaml:"model,omitempty"`
	ModelTiers map[string]map[string]string `json:"model_tiers,omitempty" yaml:"model_tiers,omitempty"` // harness -> tier -> model
	Permission *LaunchPermission            `json:"permission,omitempty" yaml:"permission,omitempty"`
	Env        map[string]string            `json:"env,omitempty" yaml:"env,omitempty"`
	EnvFiles   map[string]SecretRef         `json:"env_files,omitempty" yaml:"env_files,omitempty"` // env name -> secret reference, never a value
	MCP        *LaunchMCP                   `json:"mcp,omitempty" yaml:"mcp,omitempty"`
	Limits     *LaunchLimits                `json:"limits,omitempty" yaml:"limits,omitempty"`
	Placement  *LaunchPlacement             `json:"placement,omitempty" yaml:"placement,omitempty"`
	Extensions map[string]map[string]any    `json:"extensions,omitempty" yaml:"extensions,omitempty"`
}

// LaunchHarness is the agent runtime that runs the agent: a CLI or host such as
// claude, codex, agy, nanite or opencode, with its adapter and transport.
type LaunchHarness struct {
	Name      string `json:"name,omitempty" yaml:"name,omitempty"`
	Adapter   string `json:"adapter,omitempty" yaml:"adapter,omitempty"`
	Transport string `json:"transport,omitempty" yaml:"transport,omitempty"`
	Version   string `json:"version,omitempty" yaml:"version,omitempty"`
}

// LaunchModel picks the model. Vendor is the API vendor (anthropic, openai...),
// distinct from the harness.
type LaunchModel struct {
	Tier   string `json:"tier,omitempty" yaml:"tier,omitempty"`
	Name   string `json:"name,omitempty" yaml:"name,omitempty"`
	Vendor string `json:"vendor,omitempty" yaml:"vendor,omitempty"`
	Effort string `json:"effort,omitempty" yaml:"effort,omitempty"`
}

type LaunchPermission struct {
	Mode string `json:"mode" yaml:"mode"`
}

// SecretRef names a secret without holding it (the Registry's secret reference
// shape: kind is always "secret").
type SecretRef struct {
	Authority string `json:"authority" yaml:"authority"`
	Kind      string `json:"kind" yaml:"kind"`
	ID        string `json:"id" yaml:"id"`
	URI       string `json:"uri,omitempty" yaml:"uri,omitempty"`
}

type LaunchMCP struct {
	Servers   []string `json:"servers,omitempty" yaml:"servers,omitempty"` // MCP server ids
	ConfigRef string   `json:"config_ref,omitempty" yaml:"config_ref,omitempty"`
	Strict    *bool    `json:"strict,omitempty" yaml:"strict,omitempty"`
}

// LaunchLimits are the launch's budgets. Zero means unset.
type LaunchLimits struct {
	MaxDurationMS   int64   `json:"max_duration_ms,omitempty" yaml:"max_duration_ms,omitempty"`
	IdleTimeoutMS   int64   `json:"idle_timeout_ms,omitempty" yaml:"idle_timeout_ms,omitempty"`
	TokenBudget     int64   `json:"token_budget,omitempty" yaml:"token_budget,omitempty"`
	MaxTurns        int64   `json:"max_turns,omitempty" yaml:"max_turns,omitempty"`
	MaxOutputTokens int64   `json:"max_output_tokens,omitempty" yaml:"max_output_tokens,omitempty"`
	ContextWindow   int64   `json:"context_window,omitempty" yaml:"context_window,omitempty"`
	CostBudget      float64 `json:"cost_budget,omitempty" yaml:"cost_budget,omitempty"`
}

type LaunchPlacement struct {
	Launcher    string           `json:"launcher,omitempty" yaml:"launcher,omitempty"`
	Host        string           `json:"host,omitempty" yaml:"host,omitempty"`
	Machine     string           `json:"machine,omitempty" yaml:"machine,omitempty"`
	MaxSessions int64            `json:"max_sessions,omitempty" yaml:"max_sessions,omitempty"`
	Workspace   *LaunchWorkspace `json:"workspace,omitempty" yaml:"workspace,omitempty"`
}

type LaunchWorkspace struct {
	Isolation string `json:"isolation,omitempty" yaml:"isolation,omitempty"`
	WorkDir   string `json:"work_dir,omitempty" yaml:"work_dir,omitempty"`
}

var (
	ErrProfileCycle   = errors.New("launch profile extends cycle")
	ErrProfileMissing = errors.New("launch profile not found")
)

// Validate checks the closed vocabularies and shape. It does not check that
// referenced profiles, servers or secrets exist.
func (p LaunchProfile) Validate() error {
	if p.Schema != LaunchProfileSchema {
		return fmt.Errorf("schema: want %s, got %q", LaunchProfileSchema, p.Schema)
	}
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Name) == "" {
		return errors.New("id and name are required")
	}
	if p.Permission != nil {
		switch p.Permission.Mode {
		case PermissionDefault, PermissionAcceptEdits, PermissionPlan, PermissionAuto, PermissionYolo:
		default:
			return fmt.Errorf("permission.mode: unknown %q", p.Permission.Mode)
		}
	}
	if p.Model != nil && p.Model.Tier != "" {
		switch p.Model.Tier {
		case TierFast, TierStandard, TierMax, TierCreative:
		default:
			return fmt.Errorf("model.tier: unknown %q", p.Model.Tier)
		}
	}
	for name, ref := range p.EnvFiles {
		if ref.Kind != "secret" || ref.Authority == "" || ref.ID == "" {
			return fmt.Errorf("env_files.%s: a secret reference (authority, kind secret, id) is required", name)
		}
	}
	return nil
}

// Resolve layers a profile over its extends chain: for each parent in order
// (each resolved first), then the profile itself, later values win. Scalars are
// replaced when set; maps merge by key (extensions merge per owner key); MCP
// servers and Extends lists are replaced, not appended. lookup returns a
// profile by id. The result has no Extends.
func Resolve(p LaunchProfile, lookup func(id string) (LaunchProfile, bool)) (LaunchProfile, error) {
	return resolve(p, lookup, map[string]bool{})
}

func resolve(p LaunchProfile, lookup func(string) (LaunchProfile, bool), seen map[string]bool) (LaunchProfile, error) {
	if seen[p.ID] {
		return LaunchProfile{}, fmt.Errorf("%w at %s", ErrProfileCycle, p.ID)
	}
	seen[p.ID] = true
	defer delete(seen, p.ID)
	var out LaunchProfile
	for _, id := range p.Extends {
		parent, ok := lookup(id)
		if !ok {
			return LaunchProfile{}, fmt.Errorf("%w: %s", ErrProfileMissing, id)
		}
		r, err := resolve(parent, lookup, seen)
		if err != nil {
			return LaunchProfile{}, err
		}
		out = Overlay(out, r)
	}
	out = Overlay(out, p)
	out.Schema, out.ID, out.Name, out.Summary, out.Owner = p.Schema, p.ID, p.Name, p.Summary, p.Owner
	out.Extends = nil
	return out, nil
}

// Overlay returns base with top's set fields applied (the merge Resolve uses;
// also how a deployment overlay or per-launch override is applied).
func Overlay(base, top LaunchProfile) LaunchProfile {
	out := base
	if top.Harness != nil {
		h := LaunchHarness{}
		if base.Harness != nil {
			h = *base.Harness
		}
		h.Name, h.Adapter, h.Transport, h.Version = pick(h.Name, top.Harness.Name), pick(h.Adapter, top.Harness.Adapter), pick(h.Transport, top.Harness.Transport), pick(h.Version, top.Harness.Version)
		out.Harness = &h
	}
	if top.Model != nil {
		m := LaunchModel{}
		if base.Model != nil {
			m = *base.Model
		}
		m.Tier, m.Name, m.Vendor, m.Effort = pick(m.Tier, top.Model.Tier), pick(m.Name, top.Model.Name), pick(m.Vendor, top.Model.Vendor), pick(m.Effort, top.Model.Effort)
		out.Model = &m
	}
	if len(top.ModelTiers) > 0 {
		merged := map[string]map[string]string{}
		for h, tiers := range base.ModelTiers {
			merged[h] = mergeStrings(nil, tiers)
		}
		for h, tiers := range top.ModelTiers {
			merged[h] = mergeStrings(merged[h], tiers)
		}
		out.ModelTiers = merged
	}
	if top.Permission != nil {
		perm := *top.Permission
		out.Permission = &perm
	}
	if len(top.Env) > 0 {
		out.Env = mergeStrings(base.Env, top.Env)
	}
	if len(top.EnvFiles) > 0 {
		files := map[string]SecretRef{}
		for k, v := range base.EnvFiles {
			files[k] = v
		}
		for k, v := range top.EnvFiles {
			files[k] = v
		}
		out.EnvFiles = files
	}
	if top.MCP != nil {
		m := LaunchMCP{}
		if base.MCP != nil {
			m = *base.MCP
		}
		if top.MCP.Servers != nil {
			m.Servers = append([]string(nil), top.MCP.Servers...)
		}
		m.ConfigRef = pick(m.ConfigRef, top.MCP.ConfigRef)
		if top.MCP.Strict != nil {
			strict := *top.MCP.Strict
			m.Strict = &strict
		}
		out.MCP = &m
	}
	if top.Limits != nil {
		l := LaunchLimits{}
		if base.Limits != nil {
			l = *base.Limits
		}
		t := top.Limits
		l.MaxDurationMS, l.IdleTimeoutMS, l.TokenBudget, l.MaxTurns = pickInt(l.MaxDurationMS, t.MaxDurationMS), pickInt(l.IdleTimeoutMS, t.IdleTimeoutMS), pickInt(l.TokenBudget, t.TokenBudget), pickInt(l.MaxTurns, t.MaxTurns)
		l.MaxOutputTokens, l.ContextWindow = pickInt(l.MaxOutputTokens, t.MaxOutputTokens), pickInt(l.ContextWindow, t.ContextWindow)
		if t.CostBudget != 0 {
			l.CostBudget = t.CostBudget
		}
		out.Limits = &l
	}
	if top.Placement != nil {
		pl := LaunchPlacement{}
		if base.Placement != nil {
			pl = *base.Placement
		}
		t := top.Placement
		pl.Launcher, pl.Host, pl.Machine, pl.MaxSessions = pick(pl.Launcher, t.Launcher), pick(pl.Host, t.Host), pick(pl.Machine, t.Machine), pickInt(pl.MaxSessions, t.MaxSessions)
		if t.Workspace != nil {
			w := LaunchWorkspace{}
			if pl.Workspace != nil {
				w = *pl.Workspace
			}
			w.Isolation, w.WorkDir = pick(w.Isolation, t.Workspace.Isolation), pick(w.WorkDir, t.Workspace.WorkDir)
			pl.Workspace = &w
		}
		out.Placement = &pl
	}
	if len(top.Extensions) > 0 {
		ext := map[string]map[string]any{}
		for owner, v := range base.Extensions {
			ext[owner] = mergeAny(nil, v)
		}
		for owner, v := range top.Extensions {
			ext[owner] = mergeAny(ext[owner], v)
		}
		out.Extensions = ext
	}
	return out
}

// ResolvedModel returns the concrete model for a resolved profile: the model
// name if set, otherwise the tier looked up in ModelTiers for the harness.
func (p LaunchProfile) ResolvedModel() (string, error) {
	if p.Model == nil {
		return "", errors.New("no model or tier")
	}
	if p.Model.Name != "" {
		return p.Model.Name, nil
	}
	harness := ""
	if p.Harness != nil {
		harness = p.Harness.Name
	}
	if m := p.ModelTiers[harness][p.Model.Tier]; m != "" {
		return m, nil
	}
	known := make([]string, 0, len(p.ModelTiers[harness]))
	for t := range p.ModelTiers[harness] {
		known = append(known, t)
	}
	sort.Strings(known)
	return "", fmt.Errorf("tier %q has no model for harness %q (known: %s)", p.Model.Tier, harness, strings.Join(known, ", "))
}

func pick(a, b string) string {
	if b != "" {
		return b
	}
	return a
}

func pickInt(a, b int64) int64 {
	if b != 0 {
		return b
	}
	return a
}

func mergeStrings(a, b map[string]string) map[string]string {
	out := make(map[string]string, len(a)+len(b))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func mergeAny(a, b map[string]any) map[string]any {
	out := make(map[string]any, len(a)+len(b))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}
