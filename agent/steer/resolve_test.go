package steer

import (
	"encoding/json"
	"reflect"
	"slices"
	"sync"
	"testing"
)

func TestContextResolve(t *testing.T) {
	r, err := NewRegistry(Preset{Name: "general", Slots: []string{"base"}, Instructions: "Base guidance.", Tools: []string{"read"}, ToolsOnly: []string{"read", "write"}, Delivery: "normal"})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []struct {
		layer  Layer
		source string
		p      Preset
	}{
		{LayerModule, "editor", Preset{Name: "engineering", Slots: []string{"engineering", "base"}, Tools: []string{"read", "write"}, Knowledge: Knowledge{Refs: []string{"guide"}, TokenBudget: 500}}},
		{LayerApp, "", Preset{Name: "focus", Delivery: "hold", Dispatch: []string{"seat"}}},
		{LayerOwner, "", Preset{Name: "focus", Instructions: "Owner guidance.", ToolsOnly: []string{"read"}, Skills: []string{"review"}, Knowledge: Knowledge{Refs: []string{"guide", "notes"}, TokenBudget: 1000}, Delivery: "digest", Dispatch: []string{"subtask"}}},
	} {
		if err := r.Add(e.layer, e.source, e.p); err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.Resolve("general", "engineering", "focus")
	if err != nil {
		t.Fatal(err)
	}
	p := got.Preset
	if !reflect.DeepEqual(p.Slots, []string{"base", "engineering"}) || p.Delivery != "digest" || p.Instructions != "Base guidance.\n\nOwner guidance." || !reflect.DeepEqual(p.Dispatch, []string{"subtask"}) {
		t.Fatalf("merge: %+v", p)
	}
	if !reflect.DeepEqual(p.Knowledge.Refs, []string{"guide", "notes"}) || p.Knowledge.TokenBudget != 1000 {
		t.Fatalf("knowledge: %+v", p.Knowledge)
	}
	if !got.AllowsTool("read", nil) || got.AllowsTool("write", nil) || !got.AllowsTool("ask", []string{"ask"}) {
		t.Fatalf("allowlist: %+v", got)
	}
	if got.Fields["delivery"][0].Origin.Layer != LayerOwner {
		t.Fatal("missing owner provenance")
	}
	p.Knowledge.Refs[0] = "changed"
	again, _ := r.Resolve("general", "engineering", "focus")
	if again.Preset.Knowledge.Refs[0] != "guide" {
		t.Fatal("caller mutated the registry")
	}
	if _, _, ok := r.Get("focus"); !ok {
		t.Fatal("owner preset absent")
	}
}

func TestResolveDuringOwnerEdits(t *testing.T) {
	r, _ := NewRegistry(Preset{Name: "base", ToolsOnly: []string{"read"}})
	_ = r.Add(LayerOwner, "", Preset{Name: "focus", ToolsOnly: []string{"write"}})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 100 {
			_ = r.Add(LayerOwner, "", Preset{Name: "focus", ToolsOnly: []string{"write"}})
			_ = r.Remove(LayerOwner, "", "focus")
		}
	}()
	for range 100 {
		got := Resolve(r, "focus", nil, DefaultPolicy())
		if !got.ToolsRestricted || slices.Contains(got.Preset.ToolsOnly, "write") {
			t.Errorf("default restriction was lost: %+v", got)
		}
	}
	wg.Wait()
}

func TestDisjointAllowlistsStayRestrictedAcrossJSON(t *testing.T) {
	r, _ := NewRegistry(Preset{Name: "base", ToolsOnly: []string{"read"}})
	_ = r.Add(LayerOwner, "", Preset{Name: "other", ToolsOnly: []string{"write"}})
	_ = r.Add(LayerOwner, "", Preset{Name: "unset"})
	x, err := r.Resolve("base", "other", "unset")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(x)
	var round ResolvedPreset
	if err := json.Unmarshal(b, &round); err != nil {
		t.Fatal(err)
	}
	if !round.ToolsRestricted || round.AllowsTool("write", nil) || round.AllowsTool("read", nil) || !round.AllowsTool("ask", []string{"ask"}) {
		t.Fatalf("empty intersection widened: %s", b)
	}
	free, _ := r.Resolve("unset")
	if !free.AllowsTool("anything", nil) {
		t.Fatal("unset restricted tools")
	}
}

func TestPinCanSelectTheDefaultOverFocus(t *testing.T) {
	r, _ := NewRegistry(Preset{Name: "general", Delivery: "now", Instructions: "General."})
	_ = r.Add(LayerModule, "editor", Preset{Name: "engineering", Delivery: "digest"})
	got, err := r.Resolve("general", "engineering", "general")
	if err != nil {
		t.Fatal(err)
	}
	if got.Preset.Name != "general" || got.Preset.Delivery != "now" || got.Preset.Instructions != "General." {
		t.Fatalf("the deliberate default lost to focus: %+v", got)
	}
}

func TestOutputFacetsShadowAndSurviveTrace(t *testing.T) {
	c := Classification{FacetKind: {Label: "question", P: .9}, FacetUrgency: {Label: "high", P: .8}}
	for f, r := range c {
		if v := DefaultPolicy().Judge(f, r); v.Outcome != OutcomeRecord || v.Gate != GateShadow {
			t.Fatalf("%s applied: %+v", f, v)
		}
	}
	_, raw, _, _ := (Decision{Classified: c}).TraceFields()
	var trace struct {
		Result Classification `json:"result"`
	}
	if err := json.Unmarshal(raw, &trace); err != nil {
		t.Fatal(err)
	}
	if !knownFacet(FacetKind) || !knownFacet(FacetUrgency) {
		t.Fatal("output facets not recognized")
	}
	if !reflect.DeepEqual(trace.Result, c) {
		t.Fatalf("output classifications lost: %s", raw)
	}
}
