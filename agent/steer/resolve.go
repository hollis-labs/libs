package steer

import (
	"fmt"
	"slices"
	"strings"
)

// PresetSource explains one contribution to a resolved context.
type PresetSource struct {
	Name   string `json:"name"`
	Origin Origin `json:"origin"`
}

// ResolvedPreset combines registered contexts. ToolsRestricted distinguishes an
// empty allowlist intersection (deny everything except the host's safety floor)
// from no restriction. Consumers must use it, not len(Preset.ToolsOnly).
type ResolvedPreset struct {
	Preset          Preset                    `json:"preset"`
	ToolsRestricted bool                      `json:"tools_restricted"`
	Sources         []PresetSource            `json:"sources"`
	Fields          map[string][]PresetSource `json:"fields"`
}

// Resolve combines names in increasing selection precedence (default, focus,
// accepted suggestion, owner pin). Definitions of each name are combined in
// increasing layer order. Lists union; instructions append; non-empty scalars
// and dispatch come from the highest precedence definition setting them.
// Set hard allowlists intersect. Unset allowlists cannot widen a restriction.
func (r *Registry) Resolve(names ...string) (ResolvedPreset, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.resolve(names...)
}

func (r *Registry) resolve(names ...string) (ResolvedPreset, error) {
	out := ResolvedPreset{Fields: map[string][]PresetSource{}}
	for i, name := range names {
		// A pin may deliberately select the default/focus context again. Its
		// final occurrence carries that higher selection precedence.
		if name == "" || slices.Contains(names[i+1:], name) {
			continue
		}
		entries := slices.Clone(r.entries[name])
		if len(entries) == 0 {
			return ResolvedPreset{}, fmt.Errorf("%w: %s", ErrUnknownPreset, name)
		}
		// First module wins a tie, matching Get. Reverse stable ties so it is
		// applied last for scalars, while keeping both modules' list contributions.
		slices.Reverse(entries)
		slices.SortStableFunc(entries, func(a, b entry) int { return int(a.origin.Layer - b.origin.Layer) })
		for _, e := range entries {
			p := e.preset
			src := PresetSource{Name: name, Origin: e.origin}
			out.Sources = append(out.Sources, src)
			out.Preset.Name = name
			union := func(field string, dst *[]string, values []string) {
				if len(values) == 0 {
					return
				}
				for _, value := range values {
					if !slices.Contains(*dst, value) {
						*dst = append(*dst, value)
					}
				}
				out.Fields[field] = append(out.Fields[field], src)
			}
			union("slots", &out.Preset.Slots, p.Slots)
			union("tools", &out.Preset.Tools, p.Tools)
			union("reflexes", &out.Preset.Reflexes, p.Reflexes)
			union("rules", &out.Preset.Rules, p.Rules)
			union("knowledge", &out.Preset.Knowledge.Refs, p.Knowledge.Refs)
			union("skills", &out.Preset.Skills, p.Skills)
			if p.Knowledge.TokenBudget > 0 {
				out.Preset.Knowledge.TokenBudget = p.Knowledge.TokenBudget
				out.Fields["knowledge.token_budget"] = []PresetSource{src}
			}
			for _, clue := range p.Clues {
				if !slices.Contains(out.Preset.Clues, clue) {
					out.Preset.Clues = append(out.Preset.Clues, clue)
				}
			}
			if len(p.Clues) > 0 {
				out.Fields["clues"] = append(out.Fields["clues"], src)
			}
			if p.Instructions != "" {
				out.Preset.Instructions = strings.TrimSpace(out.Preset.Instructions + "\n\n" + p.Instructions)
				out.Fields["instructions"] = append(out.Fields["instructions"], src)
			}
			for _, f := range []struct {
				name  string
				dst   *string
				value string
			}{
				{"about", &out.Preset.About, p.About}, {"icon", &out.Preset.Icon, p.Icon},
				{"color", &out.Preset.Color, p.Color}, {"output_style", &out.Preset.OutputStyle, p.OutputStyle},
				{"delivery", &out.Preset.Delivery, p.Delivery},
			} {
				if f.value != "" {
					*f.dst = f.value
					out.Fields[f.name] = []PresetSource{src}
				}
			}
			if len(p.Dispatch) > 0 {
				out.Preset.Dispatch = slices.Clone(p.Dispatch)
				out.Fields["dispatch"] = []PresetSource{src}
			}
			if len(p.ToolsOnly) > 0 {
				if !out.ToolsRestricted {
					out.Preset.ToolsOnly = slices.Clone(p.ToolsOnly)
				} else {
					out.Preset.ToolsOnly = slices.DeleteFunc(out.Preset.ToolsOnly, func(tool string) bool { return !slices.Contains(p.ToolsOnly, tool) })
				}
				out.ToolsRestricted = true
				out.Fields["tools_only"] = append(out.Fields["tools_only"], src)
			}
		}
	}
	return out, nil
}

// AllowsTool applies the merged restriction while retaining the host's explicit
// safety floor (asking the owner, showing cards, citations and approvals).
func (r ResolvedPreset) AllowsTool(name string, floor []string) bool {
	return !r.ToolsRestricted || slices.Contains(floor, name) || slices.Contains(r.Preset.ToolsOnly, name)
}
