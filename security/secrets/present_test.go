package secrets_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hollis-labs/libs/security/secrets"
	"github.com/hollis-labs/libs/security/secrets/secretstest"
)

// Present answers what Resolve would, with the same configuration, and
// reads nothing: for every reference below, Present is true exactly when
// Resolve succeeds, and an error of Present has Resolve's kind.
func TestPresentMatchesResolve(t *testing.T) {
	home, state, other := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(path, value string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(state, "nanite", "openai"), "managed-fixture\n", 0o600)
	write(filepath.Join(home, ".keys", "gw"), "home-fixture\n", 0o600)
	write(filepath.Join(other, "open"), "open-fixture\n", 0o644)
	write(filepath.Join(other, "empty"), "", 0o600)
	write(filepath.Join(other, "outside"), "outside-fixture\n", 0o600)
	if err := os.Symlink(filepath.Join(other, "outside"), filepath.Join(home, "escape")); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"SET_VAR": "env-fixture", "BLANK_VAR": "  ", "FALLBACK_VAR": "fb-fixture"}
	lookup := func(name string) (string, bool) { v, ok := env[name]; return v, ok }
	store := &secretstest.FakeStore{}
	store.Put("hollis", "nanite/present", "keychain-fixture")
	r := secrets.New(secrets.WithStore(store), secrets.WithEnv(), secrets.WithEnvLookup(lookup),
		secrets.WithHome(func() (string, error) { return home, nil }), secrets.WithStateDir(state),
		secrets.WithEnvFallback(func(ref secrets.Ref) []string {
			if ref.Key() == "nanite/fallback" {
				return []string{"FALLBACK_VAR"}
			}
			return nil
		}))
	for _, tc := range []struct {
		ref     string
		present bool
		kind    secrets.Kind // Present's error kind, "" for none
	}{
		{ref: "file://nanite/openai", present: true},                               // managed, under WithStateDir
		{ref: "file://nanite/missing"},                                             // managed, absent
		{ref: "file://nanite/.hidden", kind: secrets.KindInvalid},                  // a managed name Resolve refuses
		{ref: "file://nanite/a b", kind: secrets.KindInvalid},                      // likewise
		{ref: "file://~/.keys/gw", present: true},                                  // ~ through WithHome
		{ref: "file://~/.keys/none"},                                               // absent under home
		{ref: "file://" + filepath.Join(other, "open"), kind: secrets.KindInvalid}, // too open
		{ref: "file://" + filepath.Join(other, "empty"), kind: secrets.KindEmpty},
		{ref: "file://~/escape", kind: secrets.KindInvalid}, // a symlink out of its roots
		{ref: "env://SET_VAR", present: true},
		{ref: "env://UNSET_VAR"},
		{ref: "env://BLANK_VAR"},
		{ref: "env://9BAD", kind: secrets.KindInvalid},
		{ref: "keychain://nanite/present", kind: secrets.KindNotProbable}, // cannot tell without reading
		{ref: "keychain://nanite/fallback", present: true},                // the fallback variable answers
	} {
		t.Run(tc.ref, func(t *testing.T) {
			present, err := r.Present(t.Context(), tc.ref)
			if present != tc.present || secrets.KindOf(err) != tc.kind {
				t.Fatalf("Present = %v, %v (kind %q); want %v, kind %q", present, err, secrets.KindOf(err), tc.present, tc.kind)
			}
			if tc.kind == secrets.KindNotProbable {
				return
			}
			_, rerr := r.Resolve(t.Context(), tc.ref)
			if (rerr == nil) != present {
				t.Errorf("Present %v but Resolve error %v", present, rerr)
			}
			if err != nil && secrets.KindOf(rerr) != secrets.KindOf(err) {
				t.Errorf("Present kind %q, Resolve kind %q", secrets.KindOf(err), secrets.KindOf(rerr))
			}
		})
	}
}

// Present reads no keychain entry, feeds no redactor and makes no audit
// event: only Resolve does.
func TestPresentReadsNothing(t *testing.T) {
	store := &secretstest.FakeStore{}
	store.Put("hollis", "nanite/present", "keychain-fixture")
	var events int
	r := secrets.New(secrets.WithStore(store), secrets.WithAudit(func(secrets.Event) { events++ }))
	if _, err := r.Present(t.Context(), "keychain://nanite/present"); secrets.KindOf(err) != secrets.KindNotProbable {
		t.Fatalf("keychain Present: %v", err)
	}
	if calls := store.Calls(); len(calls) != 0 || events != 0 {
		t.Errorf("Present touched the store %q or audited %d events", calls, events)
	}
}
