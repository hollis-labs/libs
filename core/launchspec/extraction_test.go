package launchspec_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/hollis-labs/libs/core/launchspec"
)

// These behavior fixtures also run against the immutable extraction source.
// They deliberately pin existing boundaries, including permissive validation;
// changing catalog schemas is a separate operation from moving this package.
func TestExtractionProfileOverlayWire(t *testing.T) {
	const baseJSON = `{"schema":"launch_profile/2","id":"base","name":"Base","summary":"summary","owner":"owner","extends":["ancestor"],"harness":{"name":"codex","adapter":"native","transport":"stdio","version":"1"},"model":{"tier":"standard","name":"pinned","vendor":"vendor","effort":"low"},"model_tiers":{"codex":{"standard":"model-a","fast":"model-b"}},"permission":{"mode":"plan"},"env":{"A":"a","B":"b"},"env_files":{"TOKEN":{"authority":"file","kind":"secret","id":"token"}},"mcp":{"servers":["old"],"config_ref":"config","strict":true},"limits":{"max_duration_ms":10,"idle_timeout_ms":20,"token_budget":30,"max_turns":40,"max_output_tokens":50,"context_window":60,"cost_budget":1.5},"placement":{"launcher":"local","host":"host-id","machine":"machine-id","max_sessions":2,"workspace":{"isolation":"worktree","work_dir":"work"}},"extensions":{"app":{"keep":true,"replace":"base"}}}`
	const topJSON = `{"schema":"ignored","id":"top","name":"Top","extends":["other"],"harness":{"version":"2"},"model":{"effort":"high"},"model_tiers":{"codex":{"fast":"model-c"}},"permission":{"mode":"auto"},"env":{"B":""},"env_files":{"TOKEN":{"authority":"file","kind":"secret","id":"new-token","uri":"secret:token"}},"mcp":{"servers":[],"strict":false},"limits":{"max_duration_ms":0,"token_budget":-1,"cost_budget":0},"placement":{"max_sessions":0,"workspace":{"work_dir":"next"}},"extensions":{"app":{"replace":null}}}`
	const wantJSON = `{"schema":"launch_profile/2","id":"base","name":"Base","summary":"summary","owner":"owner","extends":["ancestor"],"harness":{"name":"codex","adapter":"native","transport":"stdio","version":"2"},"model":{"tier":"standard","name":"pinned","vendor":"vendor","effort":"high"},"model_tiers":{"codex":{"fast":"model-c","standard":"model-a"}},"permission":{"mode":"auto"},"env":{"A":"a","B":""},"env_files":{"TOKEN":{"authority":"file","kind":"secret","id":"new-token","uri":"secret:token"}},"mcp":{"config_ref":"config","strict":false},"limits":{"max_duration_ms":10,"idle_timeout_ms":20,"token_budget":-1,"max_turns":40,"max_output_tokens":50,"context_window":60,"cost_budget":1.5},"placement":{"launcher":"local","host":"host-id","machine":"machine-id","max_sessions":2,"workspace":{"isolation":"worktree","work_dir":"next"}},"extensions":{"app":{"keep":true,"replace":null}}}`
	var base, top launchspec.LaunchProfile
	decodeFixture(t, baseJSON, &base)
	decodeFixture(t, topJSON, &top)
	beforeBase, beforeTop := wireFixture(t, base), wireFixture(t, top)
	got := launchspec.Overlay(base, top)
	if wire := wireFixture(t, got); wire != wantJSON {
		t.Fatalf("overlay wire\n got: %s\nwant: %s", wire, wantJSON)
	}
	if wireFixture(t, base) != beforeBase || wireFixture(t, top) != beforeTop {
		t.Fatal("overlay mutated an input")
	}
	if got.MCP.Servers != nil {
		t.Fatalf("empty servers must clear to nil: %#v", got.MCP.Servers)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("existing shape validator must accept this payload: %v", err)
	}
	if model, err := got.ResolvedModel(); err != nil || model != "pinned" {
		t.Fatalf("explicit model must beat tier: %q, %v", model, err)
	}
	// A nil list preserves the base, even with an otherwise present MCP object.
	kept := launchspec.Overlay(base, launchspec.LaunchProfile{MCP: &launchspec.LaunchMCP{}})
	if !reflect.DeepEqual(kept.MCP.Servers, []string{"old"}) || !*kept.MCP.Strict {
		t.Fatalf("unset MCP fields changed: %+v", kept.MCP)
	}
}

func TestExtractionResolveOrderAndErrors(t *testing.T) {
	parents := map[string]launchspec.LaunchProfile{
		"root":  {ID: "root", Env: map[string]string{"A": "root", "B": "root"}},
		"left":  {ID: "left", Extends: []string{"root"}, Env: map[string]string{"A": "left"}},
		"right": {ID: "right", Extends: []string{"root"}, Env: map[string]string{"A": "right"}},
	}
	lookup := func(id string) (launchspec.LaunchProfile, bool) { p, ok := parents[id]; return p, ok }
	child := launchspec.LaunchProfile{Schema: launchspec.LaunchProfileSchema, ID: "child", Name: "Child", Extends: []string{"left", "right"}, Env: map[string]string{"B": "child"}}
	got, err := launchspec.Resolve(child, lookup)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"schema":"launch_profile/2","id":"child","name":"Child","env":{"A":"right","B":"child"}}`
	if wire := wireFixture(t, got); wire != want {
		t.Fatalf("resolved wire = %s, want %s", wire, want)
	}
	// Reusing an ancestor in a diamond is not a cycle; an active path is.
	parents["root"] = launchspec.LaunchProfile{ID: "root", Extends: []string{"left"}}
	if _, err := launchspec.Resolve(child, lookup); !errors.Is(err, launchspec.ErrProfileCycle) || err.Error() != "launch profile extends cycle at left" {
		t.Fatalf("cycle identity/message changed: %v", err)
	}
	delete(parents, "root")
	if _, err := launchspec.Resolve(child, lookup); !errors.Is(err, launchspec.ErrProfileMissing) || err.Error() != "launch profile not found: root" {
		t.Fatalf("missing identity/message changed: %v", err)
	}
}

func TestExtractionValidationBoundary(t *testing.T) {
	const input = `{"schema":"launch_profile/2","id":"profile","name":"Profile","unknown":true,"harness":{"name":"custom"},"limits":{"max_turns":-1},"env":{"VALUE":"opaque"}}`
	var p launchspec.LaunchProfile
	decodeFixture(t, input, &p)
	if err := p.Validate(); err != nil {
		t.Fatalf("shape validator gained catalog policy: %v", err)
	}
	p.Permission = &launchspec.LaunchPermission{Mode: "bypassPermissions"}
	if err := p.Validate(); err == nil || err.Error() != `permission.mode: unknown "bypassPermissions"` {
		t.Fatalf("permission diagnostic changed: %v", err)
	}
	p.Permission = nil
	p.Harness.Name = "custom"
	p.Model = &launchspec.LaunchModel{Tier: "max"}
	p.ModelTiers = map[string]map[string]string{"custom": {"standard": "a", "fast": "b"}}
	if _, err := p.ResolvedModel(); err == nil || err.Error() != `tier "max" has no model for harness "custom" (known: fast, standard)` {
		t.Fatalf("model diagnostic ordering changed: %v", err)
	}
}

func TestExtractionDigestAndZeroWire(t *testing.T) {
	// Digests are opaque. No normalization, prefix checking or hashing occurs.
	const digestJSON = `{"definition":"SHA256:00Aa","assignment":"opaque:value","launch_profile":"","kickoff":"sha512:AbCd"}`
	var digests launchspec.Digests
	decodeFixture(t, digestJSON, &digests)
	if got := wireFixture(t, digests); got != digestJSON {
		t.Fatalf("digest bytes changed: %s", got)
	}
	var limits launchspec.Limits
	decodeFixture(t, `{"max_duration_ms":0,"tool_output_bytes":0,"max_turns":0,"cost_budget":0}`, &limits)
	if limits.MaxDurationMs == nil || limits.ToolOutputBytes == nil || limits.MaxTurns == nil || limits.CostBudget == nil {
		t.Fatal("explicit assignment zero lost its presence")
	}
	const wantLimits = `{"max_duration_ms":0,"cost_budget":0,"tool_output_bytes":0,"max_turns":0}`
	if got := wireFixture(t, limits); got != wantLimits {
		t.Fatalf("assignment zero wire changed: %s", got)
	}
	if got := wireFixture(t, launchspec.LaunchLimits{}); got != `{}` {
		t.Fatalf("unset profile limits changed: %s", got)
	}
}

func decodeFixture(t *testing.T, input string, dst any) {
	t.Helper()
	if err := json.Unmarshal([]byte(input), dst); err != nil {
		t.Fatal(err)
	}
}

func wireFixture(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
