package agentdir

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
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

// A missing skills directory has no skills; a skills path that is not a
// real directory is still an error.
func TestTolerantListingDirectoryErrors(t *testing.T) {
	refs, skipped, err := ListSkillsTolerant(filepath.Join(t.TempDir(), "missing"))
	if err != nil || refs != nil || skipped != nil {
		t.Errorf("missing dir: %v %v %v", refs, skipped, err)
	}
	file := filepath.Join(t.TempDir(), "skills")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ListSkillsTolerant(file); err == nil {
		t.Error("a file as the skills directory was accepted")
	}
}
