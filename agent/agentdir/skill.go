package agentdir

import (
	"errors"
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
// removed; the ref is marked Lenient. Only a problem with dir itself (it is
// not a real directory, or cannot be read) is an error; a missing dir has
// no skills.
func ListSkillsTolerant(dir string) ([]SkillRef, []SkippedSkill, error) {
	return listSkills(dir, true, func(path string) ([]byte, error) { return readFile(path, true) })
}

func listSkills(dir string, tolerant bool, read func(string) ([]byte, error)) ([]SkillRef, []SkippedSkill, error) {
	exists, err := realDir(dir, true)
	if err != nil || !exists {
		return nil, nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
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
// set; it reports whether the fallback was used.
func parseSkillMode(raw []byte, lenient bool) (map[string]any, string, bool, error) {
	meta, body, err := parseSkill(raw)
	var yerr *yamlError
	if err == nil || !lenient || !errors.As(err, &yerr) {
		return meta, body, false, err
	}
	meta = lenientFrontmatter(yerr.front)
	if meta == nil {
		return nil, "", false, err
	}
	return meta, yerr.body, true, nil
}

// yamlError is frontmatter strict YAML rejected, with what the lenient
// fallback reads.
type yamlError struct {
	front, body string
	err         error
}

func (e *yamlError) Error() string { return e.err.Error() }
func (e *yamlError) Unwrap() error { return e.err }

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
	first, rest, ok := strings.Cut(text, "\n")
	if !ok || strings.TrimSuffix(first, "\r") != "---" {
		return nil, text, nil
	}
	remaining := rest
	for remaining != "" {
		line, next, _ := strings.Cut(remaining, "\n")
		if strings.TrimSuffix(line, "\r") == "---" {
			var meta map[string]any
			front := rest[:len(rest)-len(remaining)]
			if err := yaml.Unmarshal([]byte(front), &meta); err != nil {
				return nil, "", &yamlError{front: front, body: next, err: err}
			}
			return meta, next, nil
		}
		remaining = next
	}
	return nil, "", fmt.Errorf("unterminated skill frontmatter")
}
