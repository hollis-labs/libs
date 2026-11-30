package extract

import (
	"regexp"
	"slices"
	"strings"
)

// Entity is a named thing found in extracted text.
type Entity struct {
	Kind       string  `json:"kind"`
	Value      string  `json:"value"`
	Source     string  `json:"source"`
	Confidence float64 `json:"confidence"`
}

// EntityRules configures [ExtractEntities]. Tool names are deployment-specific,
// so the application supplies its own list; [DefaultEntityRules] carries only
// widely known public tool names.
type EntityRules struct {
	// KnownTools are lower-case keywords recorded as "tool" entities when they
	// occur in the text.
	KnownTools []string
	// StrongTools are the subset of KnownTools recorded with higher confidence.
	StrongTools []string
}

// DefaultEntityRules returns the built-in rules.
func DefaultEntityRules() EntityRules {
	return EntityRules{
		KnownTools:  []string{"claude code", "ollama", "sqlite", "chatgpt", "mcp"},
		StrongTools: []string{"ollama", "sqlite"},
	}
}

var modelPattern = regexp.MustCompile(`\b(?:gpt-[a-z0-9._-]+|llama[a-z0-9._:-]*|claude[a-z0-9._:-]*|qwen[a-z0-9._:-]*|deepseek[a-z0-9._:-]*|codestral[a-z0-9._:-]*|starcoder[a-z0-9._:-]*)\b`)

const minSharedEntityConfidence = 0.8

// ExtractEntities finds model names (by pattern) and known tools (by keyword) in
// the given texts. The result is de-duplicated and sorted by kind, value, source.
func ExtractEntities(rules EntityRules, texts ...string) []Entity {
	entities := make([]Entity, 0, 8)
	added := map[string]struct{}{}

	add := func(kind, value, source string, confidence float64) {
		value = normalizeEntityValue(value)
		if value == "" {
			return
		}
		if confidence <= 0 {
			return
		}
		key := kind + "\n" + value + "\n" + source
		if _, ok := added[key]; ok {
			return
		}
		added[key] = struct{}{}
		entities = append(entities, Entity{
			Kind:       kind,
			Value:      value,
			Source:     source,
			Confidence: confidence,
		})
	}

	text := strings.ToLower(strings.Join(texts, "\n"))
	for _, match := range modelPattern.FindAllString(text, -1) {
		if confidence := modelConfidence(match); confidence > 0 {
			add("model", match, "content.pattern", confidence)
		}
	}
	for _, tool := range rules.KnownTools {
		tool = strings.ToLower(strings.TrimSpace(tool))
		if tool != "" && strings.Contains(text, tool) {
			add("tool", tool, "content.keyword", toolConfidence(tool, rules.StrongTools))
		}
	}

	slices.SortFunc(entities, func(a, b Entity) int {
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		if a.Value != b.Value {
			return strings.Compare(a.Value, b.Value)
		}
		return strings.Compare(a.Source, b.Source)
	})
	return entities
}

// EntityKinds returns the full set of entity kinds ExtractEntities can produce.
// Callers that replace its output use this to scope a delete and reinsert to
// these kinds only, leaving entities from other stages alone.
func EntityKinds() []string {
	return []string{"model", "tool"}
}

// SharedByKind returns, per kind, the values present in both lists with a
// confidence of at least 0.8.
func SharedByKind(left, right []Entity) map[string][]string {
	leftByKind := map[string]map[string]struct{}{}
	rightByKind := map[string]map[string]struct{}{}

	for _, item := range left {
		if item.Confidence < minSharedEntityConfidence {
			continue
		}
		if leftByKind[item.Kind] == nil {
			leftByKind[item.Kind] = map[string]struct{}{}
		}
		leftByKind[item.Kind][item.Value] = struct{}{}
	}
	for _, item := range right {
		if item.Confidence < minSharedEntityConfidence {
			continue
		}
		if rightByKind[item.Kind] == nil {
			rightByKind[item.Kind] = map[string]struct{}{}
		}
		rightByKind[item.Kind][item.Value] = struct{}{}
	}

	out := map[string][]string{}
	for kind, leftValues := range leftByKind {
		rightValues := rightByKind[kind]
		if len(rightValues) == 0 {
			continue
		}
		shared := make([]string, 0, 2)
		for value := range leftValues {
			if _, ok := rightValues[value]; ok {
				shared = append(shared, value)
			}
		}
		if len(shared) == 0 {
			continue
		}
		slices.Sort(shared)
		out[kind] = shared
	}
	return out
}

func modelConfidence(match string) float64 {
	match = normalizeEntityValue(match)
	if match == "" {
		return 0
	}
	if _, blocked := blockedModels[match]; blocked {
		return 0
	}
	if _, ok := strongModels[match]; ok {
		return 0.9
	}
	if strings.ContainsAny(match, "0123456789") {
		return 0.88
	}
	if strings.Contains(match, "-") || strings.Contains(match, ".") || strings.Contains(match, ":") {
		return 0.84
	}
	return 0
}

func toolConfidence(tool string, strong []string) float64 {
	for _, s := range strong {
		if strings.ToLower(strings.TrimSpace(s)) == tool {
			return 0.84
		}
	}
	return 0.8
}

func normalizeEntityValue(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	raw = strings.Trim(raw, "/")
	if raw == "" || raw == "." {
		return ""
	}
	raw = strings.NewReplacer("_", "-", " ", "-").Replace(raw)
	return raw
}

var blockedModels = map[string]struct{}{
	"claude": {},
	"llama":  {},
}

var strongModels = map[string]struct{}{
	"claude-3-5-sonnet": {},
	"claude-3-7-sonnet": {},
	"claude-4-opus":     {},
	"claude-4-sonnet":   {},
	"gpt-4o":            {},
	"gpt-4.1":           {},
	"llama3.1":          {},
	"nomic-embed-text":  {},
}
