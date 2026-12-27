package agentdir

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"gopkg.in/yaml.v3"
)

// tolerantAgent is an agent directory whose skills/ has one good skill, one
// whose frontmatter strict YAML rejects (an unquoted ": " in the
// description), and the bad entries a tolerant listing skips.
func tolerantAgent(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(name, value string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"agent.md", "host.yaml"} {
		data, err := os.ReadFile(filepath.Join("examples", "agents", "stable", name))
		if err != nil {
			t.Fatal(err)
		}
		write(name, string(data))
	}
	write("skills/good/SKILL.md", "---\nname: good\ndescription: Fine\n---\ngood body")
	write("skills/colon/SKILL.md", "---\nname: \"colon\"\ndescription: Mixes audio: stems and buses\nmetadata:\n  nested: true\n---\ncolon body")
	write("skills/unterminated/SKILL.md", "---\nname: open\n")
	write("skills/huge/SKILL.md", "---\nname: huge\n---\n"+strings.Repeat("a", maxFileSize))
	write("skills/nokeys/SKILL.md", "---\n: : :\n---\nbody")
	if err := os.MkdirAll(filepath.Join(root, "skills", "fifo"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(root, "skills", "fifo", "SKILL.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(root, "skills", "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "skills", "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

func skippedNames(skipped []SkippedSkill) []string {
	var out []string
	for _, s := range skipped {
		rel := strings.TrimSuffix(s.File, string(filepath.Separator)+"SKILL.md")
		out = append(out, filepath.Base(rel))
		if s.Err == nil {
			out = append(out, "(no reason)")
		}
	}
	slices.Sort(out)
	return out
}

// Strict listing and Load are unchanged: one bad entry fails them.
func TestStrictListingStillFails(t *testing.T) {
	root := tolerantAgent(t)
	if _, err := Load(root); err == nil {
		t.Fatal("Load accepted a skills directory with bad entries")
	}
	if _, err := ListSkills(filepath.Join(root, "skills")); err == nil {
		t.Fatal("ListSkills accepted a skills directory with bad entries")
	}
}

// The tolerant listing keeps every good skill, reads the colon one leniently
// and skips the others with a reason; LoadWith matches it.
func TestTolerantListing(t *testing.T) {
	root := tolerantAgent(t)
	refs, skipped, err := ListSkillsTolerant(filepath.Join(root, "skills"))
	if err != nil {
		t.Fatal(err)
	}
	snap, err := LoadWith(root, LoadOptions{TolerantSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]struct {
		refs    []SkillRef
		skipped []SkippedSkill
	}{"ListSkillsTolerant": {refs, skipped}, "LoadWith": {snap.Skills, snap.SkippedSkills}} {
		byName := map[string]SkillRef{}
		for _, r := range got.refs {
			byName[r.Name] = r
		}
		if len(got.refs) != 2 {
			t.Errorf("%s: skills %+v, want good and colon", name, got.refs)
		}
		if r := byName["good"]; r.Description != "Fine" || r.Body != "good body" || r.Lenient {
			t.Errorf("%s: good = %+v", name, r)
		}
		if r := byName["colon"]; r.Description != "Mixes audio: stems and buses" || r.Body != "colon body" || !r.Lenient {
			t.Errorf("%s: colon = %+v", name, r)
		}
		if got, want := skippedNames(got.skipped), []string{"fifo", "huge", "linked", "nokeys", "unterminated"}; !slices.Equal(got, want) {
			t.Errorf("%s: skipped %q, want %q", name, got, want)
		}
	}
	if snap.Digest == "" {
		t.Error("no digest")
	}
}

// ReadSkill accepts what the tolerant listing accepted, and stays strict for
// a ref the listing did not mark.
func TestReadSkillFollowsTheListing(t *testing.T) {
	root := tolerantAgent(t)
	refs, _, err := ListSkillsTolerant(filepath.Join(root, "skills"))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range refs {
		meta, body, err := ReadSkill(r)
		if err != nil {
			t.Fatalf("ReadSkill(%s): %v", r.Name, err)
		}
		if meta["description"] != r.Description || body != r.Body {
			t.Errorf("ReadSkill(%s) = %v, %q", r.Name, meta, body)
		}
		if r.Lenient {
			strict := r
			strict.Lenient = false
			if _, _, err := ReadSkill(strict); err == nil {
				t.Errorf("strict ReadSkill(%s) accepted frontmatter strict YAML rejects", r.Name)
			}
		}
	}
}

// A missing skills directory has no skills. In tolerant mode a skills path
// that cannot be listed (a file, a symlink loop, no permission) is one
// skipped entry, and LoadWith keeps the rest of the agent (review L1a,
// 34293); strict Load still fails.
func TestTolerantListingDirectoryErrors(t *testing.T) {
	refs, skipped, err := ListSkillsTolerant(filepath.Join(t.TempDir(), "missing"))
	if err != nil || refs != nil || skipped != nil {
		t.Errorf("missing dir: %v %v %v", refs, skipped, err)
	}
	for name, setup := range map[string]func(t *testing.T, skills string){
		"file": func(t *testing.T, skills string) {
			if err := os.WriteFile(skills, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"symlink loop": func(t *testing.T, skills string) {
			if err := os.Symlink(skills, skills); err != nil {
				t.Fatal(err)
			}
		},
		"unreadable": func(t *testing.T, skills string) {
			if os.Geteuid() == 0 {
				t.Skip("root reads any directory")
			}
			if err := os.Mkdir(skills, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(skills, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(skills, 0o700) })
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := tolerantAgent(t)
			skills := filepath.Join(root, "skills")
			if err := os.RemoveAll(skills); err != nil {
				t.Fatal(err)
			}
			setup(t, skills)
			refs, skipped, err := ListSkillsTolerant(skills)
			if err != nil || len(refs) != 0 || len(skipped) != 1 || skipped[0].File != skills || skipped[0].Err == nil {
				t.Errorf("ListSkillsTolerant: %v %+v %v", refs, skipped, err)
			}
			snap, err := LoadWith(root, LoadOptions{TolerantSkills: true})
			if err != nil {
				t.Fatalf("tolerant LoadWith failed the agent: %v", err)
			}
			if snap.Definition.Name == "" || len(snap.Skills) != 0 || len(snap.SkippedSkills) != 1 || snap.SkippedSkills[0].File != skills {
				t.Errorf("snapshot: name %q skills %+v skipped %+v", snap.Definition.Name, snap.Skills, snap.SkippedSkills)
			}
			if _, err := Load(root); err == nil {
				t.Error("strict Load accepted it")
			}
		})
	}
}

// Strict ReadSkill and ListSkills return yaml's own error, as v0.7.0 did,
// so a caller's type assertion still holds (review L1b, 34294); only the
// tolerant path reads leniently.
func TestStrictErrorsAreYAMLs(t *testing.T) {
	dir := t.TempDir()
	skill := filepath.Join(dir, "seq", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, []byte("---\n- a\n- b\n---\nbody"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := ReadSkill(SkillRef{Name: "seq", Dir: filepath.Dir(skill), File: skill})
	// A v0.7.0 caller's direct assertion.
	if _, ok := err.(*yaml.TypeError); !ok { //nolint:errorlint // the exact type, as a v0.7.0 caller asserts it
		t.Fatalf("strict ReadSkill error is %T (%v), want *yaml.TypeError", err, err)
	}
	if _, err := ListSkills(dir); !errors.As(err, new(*yaml.TypeError)) {
		t.Errorf("strict ListSkills error %T (%v) does not wrap *yaml.TypeError", err, err)
	}
	if _, err := Load(func() string {
		root := tolerantAgent(t)
		if err := os.RemoveAll(filepath.Join(root, "skills")); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "skills", "seq"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "skills", "seq", "SKILL.md"), []byte("---\n- a\n---\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return root
	}()); !errors.As(err, new(*yaml.TypeError)) {
		t.Errorf("strict Load error %T (%v) does not wrap *yaml.TypeError", err, err)
	}
}
