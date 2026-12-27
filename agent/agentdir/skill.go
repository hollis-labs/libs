package agentdir

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// SkillRef locates an authored skill and exposes its listing metadata.
type SkillRef struct {
	Name, Description, Dir, File string
	// Body holds the instructions read alongside the listing metadata.
	Body string
	// Lenient is set by a tolerant listing (ListSkillsTolerant, or
	// LoadOptions.TolerantSkills) when strict YAML rejected the skill's
	// frontmatter and its name and description were read leniently instead.
	// ReadSkill then reads it the same way.
	Lenient bool
}

// SkippedSkill is a skill a tolerant listing left out: its SKILL.md (or its
// directory, for a symlink) and why.
type SkippedSkill struct {
	File string
	Err  error
}

// ListSkills reads frontmatter from direct child skill directories. Any bad
// entry (a symlink, an unreadable or oversized SKILL.md, frontmatter strict
// YAML rejects) fails the whole listing; ListSkillsTolerant skips it instead.
func ListSkills(dir string) ([]SkillRef, error) {
	refs, _, err := listSkills(dir, false, func(path string) ([]byte, error) { return readFile(path, true) })
	return refs, err
}

// ListSkillsTolerant lists dir's skills as ListSkills does, except that one
// bad skill never fails the others: a skill directory that is a symlink, a
// SKILL.md that is not a regular file of at most 1 MiB or cannot be read,
// and frontmatter that is unterminated are each skipped, with the reason.
// Frontmatter strict YAML rejects (an unquoted ": " in a description, which
// Claude Code accepts) is read leniently for its name and description: each
// top-level "key: value" line split at its first ": ", surrounding quotes
// removed; the ref is marked Lenient. A dir that is not a real directory or
// cannot be read (a symlink, a symlink loop, no permission) is itself one
// skipped entry, with no skills; a missing dir has no skills. The error is
// always nil: it is there for a later failure that is not a skill's.
func ListSkillsTolerant(dir string) ([]SkillRef, []SkippedSkill, error) {
	return listSkills(dir, true, func(path string) ([]byte, error) { return readFile(path, true) })
}

func listSkills(dir string, tolerant bool, read func(string) ([]byte, error)) ([]SkillRef, []SkippedSkill, error) {
	exists, err := realDir(dir, true)
	if err == nil && !exists {
		return nil, nil, nil
	}
	var entries []os.DirEntry
	if err == nil {
		entries, err = os.ReadDir(dir)
	}
	if err != nil {
		if !tolerant {
			return nil, nil, err
		}
		// The directory itself cannot be listed (a symlink, a loop, no
		// permission): it is skipped, and the rest of the agent loads.
		return nil, []SkippedSkill{{File: dir, Err: err}}, nil
	}
	var refs []SkillRef
	var skipped []SkippedSkill
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if entry.Type()&os.ModeSymlink != 0 {
			err := fmt.Errorf("agentdir: skill path %s must not be a symlink", path)
			if !tolerant {
				return nil, nil, err
			}
			skipped = append(skipped, SkippedSkill{File: path, Err: err})
			continue
		}
		if !entry.IsDir() {
			continue
		}
		file := filepath.Join(path, "SKILL.md")
		raw, err := read(file)
		if err != nil {
			if !tolerant {
				return nil, nil, err
			}
			skipped = append(skipped, SkippedSkill{File: file, Err: err})
			continue
		}
		if raw == nil {
			continue
		}
		meta, body, lenient, err := parseSkillMode(raw, tolerant)
		if err != nil {
			err = fmt.Errorf("%s: %w", file, err)
			if !tolerant {
				return nil, nil, err
			}
			skipped = append(skipped, SkippedSkill{File: file, Err: err})
			continue
		}
		name, _ := meta["name"].(string)
		if strings.TrimSpace(name) == "" {
			name = entry.Name()
		}
		desc, _ := meta["description"].(string)
		refs = append(refs, SkillRef{Name: name, Description: desc, Dir: path, File: file, Body: body, Lenient: lenient})
	}
	return refs, skipped, nil
}

// ReadSkill reads a skill's frontmatter and body from disk. A ref a tolerant
// listing marked Lenient is read leniently again, so ReadSkill accepts what
// the listing accepted; any other ref is read strictly.
func ReadSkill(ref SkillRef) (map[string]any, string, error) {
	if _, err := realDir(filepath.Dir(ref.File), false); err != nil {
		return nil, "", err
	}
	raw, err := readFile(ref.File, false)
	if err != nil {
		return nil, "", err
	}
	meta, body, _, err := parseSkillMode(raw, ref.Lenient)
	return meta, body, err
}

// parseSkillMode is parseSkill, with the lenient fallback when lenient is
// set; it reports whether the fallback was used. Without lenient, the error
// is exactly parseSkill's (yaml's own, as v0.7.0 returned it).
func parseSkillMode(raw []byte, lenient bool) (map[string]any, string, bool, error) {
	meta, body, err := parseSkill(raw)
	if err == nil || !lenient {
		return meta, body, false, err
	}
	front, body, ok := splitFrontmatter(string(raw))
	if !ok {
		return nil, "", false, err
	}
	if meta = lenientFrontmatter(front); meta == nil {
		return nil, "", false, err
	}
	return meta, body, true, nil
}

// lenientFrontmatter reads name and description from frontmatter strict YAML
// rejects, each top-level "key: value" line split at its first ": ", with
// matching surrounding quotes removed. Nil when it has neither.
func lenientFrontmatter(front string) map[string]any {
	meta := map[string]any{}
	for _, line := range strings.Split(front, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
			continue
		}
		key, value, ok := strings.Cut(line, ": ")
		if !ok || (key != "name" && key != "description") {
			continue
		}
		value = strings.TrimSpace(value)
		if n := len(value); n >= 2 && (value[0] == '"' && value[n-1] == '"' || value[0] == '\'' && value[n-1] == '\'') {
			value = value[1 : n-1]
		}
		meta[key] = value
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

func parseSkill(raw []byte) (map[string]any, string, error) {
	text := string(raw)
	front, body, ok := splitFrontmatter(text)
	if !ok {
		if first, _, cut := strings.Cut(text, "\n"); !cut || strings.TrimSuffix(first, "\r") != "---" {
			return nil, text, nil
		}
		return nil, "", fmt.Errorf("unterminated skill frontmatter")
	}
	var meta map[string]any
	if err := yaml.Unmarshal([]byte(front), &meta); err != nil {
		return nil, "", err
	}
	return meta, body, nil
}

// splitFrontmatter splits text that opens with a "---" line into the
// frontmatter before the next "---" line and the body after it. ok is false
// when text does not open with "---" or the frontmatter is unterminated.
func splitFrontmatter(text string) (front, body string, ok bool) {
	first, rest, cut := strings.Cut(text, "\n")
	if !cut || strings.TrimSuffix(first, "\r") != "---" {
		return "", "", false
	}
	remaining := rest
	for remaining != "" {
		line, next, _ := strings.Cut(remaining, "\n")
		if strings.TrimSuffix(line, "\r") == "---" {
			return rest[:len(rest)-len(remaining)], next, true
		}
		remaining = next
	}
	return "", "", false
}
