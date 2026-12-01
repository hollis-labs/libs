package launchspec

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestLaunchProfileResolveLayersAndModel(t *testing.T) {
	base := LaunchProfile{Schema: LaunchProfileSchema, ID: "as/defaults", Name: "defaults",
		Harness:    &LaunchHarness{Name: "claude"},
		ModelTiers: map[string]map[string]string{"claude": {"max": "opus", "standard": "sonnet"}, "codex": {"max": "gpt-x"}},
		Placement:  &LaunchPlacement{Launcher: "seat-host"},
		Env:        map[string]string{"A": "1", "B": "base"},
		Extensions: map[string]map[string]any{"seat": {"shape": "concurrent", "x": 1}}}
	strict := true
	seat := LaunchProfile{Schema: LaunchProfileSchema, ID: "as/lead", Name: "lead", Extends: []string{"as/defaults"},
		Model:      &LaunchModel{Tier: "max", Effort: "high"},
		Permission: &LaunchPermission{Mode: PermissionAuto},
		Env:        map[string]string{"B": "seat"},
		EnvFiles:   map[string]SecretRef{"TOKEN": {Authority: "file", Kind: "secret", ID: "/run/secrets/token"}},
		MCP:        &LaunchMCP{Servers: []string{"mcp_server:as/cerberus"}, Strict: &strict},
		Placement:  &LaunchPlacement{MaxSessions: 1},
		Extensions: map[string]map[string]any{"seat": {"shape": "continuity"}}}
	lookup := func(id string) (LaunchProfile, bool) {
		return map[string]LaunchProfile{"as/defaults": base}[id], id == "as/defaults"
	}
	r, err := Resolve(seat, lookup)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	if r.Extends != nil || r.ID != "as/lead" || r.Harness.Name != "claude" || r.Placement.Launcher != "seat-host" || r.Placement.MaxSessions != 1 {
		t.Fatalf("layering: %+v %+v", r.Harness, r.Placement)
	}
	if r.Env["A"] != "1" || r.Env["B"] != "seat" || r.Extensions["seat"]["shape"] != "continuity" || r.Extensions["seat"]["x"] != 1 {
		t.Fatalf("maps: %v %v", r.Env, r.Extensions)
	}
	if m, err := r.ResolvedModel(); err != nil || m != "opus" {
		t.Fatalf("model %q %v", m, err)
	}
	r.Model.Name = "opus-pinned"
	if m, _ := r.ResolvedModel(); m != "opus-pinned" {
		t.Fatal("name must beat tier")
	}
	if base.Env["B"] != "base" || base.Extensions["seat"]["shape"] != "concurrent" {
		t.Fatal("resolve mutated a parent")
	}
	// round trip through the wire shape
	raw, _ := json.Marshal(r)
	var back LaunchProfile
	if err := json.Unmarshal(raw, &back); err != nil || back.EnvFiles["TOKEN"].Kind != "secret" {
		t.Fatalf("round trip: %v", err)
	}
}

func TestLaunchProfileValidateAndCycles(t *testing.T) {
	ok := LaunchProfile{Schema: LaunchProfileSchema, ID: "a", Name: "a"}
	for name, p := range map[string]LaunchProfile{
		"schema":     {Schema: "launch_profile/1", ID: "a", Name: "a"},
		"permission": {Schema: LaunchProfileSchema, ID: "a", Name: "a", Permission: &LaunchPermission{Mode: "bypassPermissions"}},
		"tier":       {Schema: LaunchProfileSchema, ID: "a", Name: "a", Model: &LaunchModel{Tier: "huge"}},
		"env file":   {Schema: LaunchProfileSchema, ID: "a", Name: "a", EnvFiles: map[string]SecretRef{"T": {Authority: "file", Kind: "value", ID: "x"}}},
	} {
		if p.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if ok.Validate() != nil {
		t.Fatal("minimal profile refused")
	}
	a := LaunchProfile{Schema: LaunchProfileSchema, ID: "a", Name: "a", Extends: []string{"b"}}
	b := LaunchProfile{Schema: LaunchProfileSchema, ID: "b", Name: "b", Extends: []string{"a"}}
	lookup := func(id string) (LaunchProfile, bool) { return map[string]LaunchProfile{"a": a, "b": b}[id], true }
	if _, err := Resolve(a, lookup); !errors.Is(err, ErrProfileCycle) {
		t.Fatalf("cycle: %v", err)
	}
	if _, err := Resolve(LaunchProfile{Schema: LaunchProfileSchema, ID: "c", Name: "c", Extends: []string{"missing"}}, func(string) (LaunchProfile, bool) { return LaunchProfile{}, false }); !errors.Is(err, ErrProfileMissing) {
		t.Fatalf("missing: %v", err)
	}
}
