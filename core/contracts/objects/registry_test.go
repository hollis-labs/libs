package objects

import (
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
)

func TestRegistrySideBySide(t *testing.T) {
	r := NewRegistry()
	code, err := r.Register(noteDef(), SourceCode)
	if err != nil {
		t.Fatal(err)
	}
	if code.Source != SourceCode {
		t.Fatalf("source %s", code.Source)
	}

	// A runtime kind and a runtime version of a code kind sit beside it.
	runtimeKind := KindDef{
		Name:      "bookmark",
		Version:   1,
		Schema:    json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"url":{"type":"string"}}}`),
		Lifecycle: Lifecycle{Mutability: AppendOnly, Retention: "ttl:24h"},
	}
	if _, err := r.Register(runtimeKind, SourceRuntime); err != nil {
		t.Fatal(err)
	}
	v2 := noteDef()
	v2.Version = 2
	if _, err := r.Register(v2, SourceRuntime); err != nil {
		t.Fatal(err)
	}

	if got := r.Versions("note"); !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("versions %v", got)
	}
	latest, err := r.Latest("note")
	if err != nil || latest.Kind.Ref().Version != 2 || latest.Source != SourceRuntime {
		t.Fatalf("latest %v %v", latest, err)
	}
	var refs []string
	for _, e := range r.Entries() {
		refs = append(refs, e.Kind.Ref().String())
	}
	if !slices.Equal(refs, []string{"bookmark/1", "note/1", "note/2"}) {
		t.Fatalf("entries %v", refs)
	}
	if _, err := r.Lookup("note", 3); !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("lookup missing version: %v", err)
	}
	if _, err := r.Latest("nothing"); !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("latest missing kind: %v", err)
	}
}

func TestRegistryConflict(t *testing.T) {
	r := NewRegistry()
	first, err := r.Register(noteDef(), SourceCode)
	if err != nil {
		t.Fatal(err)
	}
	// Identical redefinition is idempotent, even from another source.
	again, err := r.Register(noteDef(), SourceRuntime)
	if err != nil {
		t.Fatal(err)
	}
	if again.Kind != first.Kind || again.Source != SourceCode {
		t.Fatal("identical redefinition did not return the existing entry")
	}
	changed := noteDef()
	changed.Lifecycle.Mutability = Mutable
	if _, err := r.Register(changed, SourceRuntime); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting redefinition: %v", err)
	}
	if e, _ := r.Lookup("note", 1); e.Kind != first.Kind {
		t.Fatal("conflict replaced the registered definition")
	}
	if _, err := r.Register(noteDef(), "plugin"); err == nil {
		t.Fatal("unknown source accepted")
	}
	bad := noteDef()
	bad.Version = 5
	bad.Schema = json.RawMessage(`{"type":"object"}`)
	if _, err := r.Register(bad, SourceRuntime); err == nil {
		t.Fatal("invalid definition registered")
	}
}

func TestRegistryChildKinds(t *testing.T) {
	r := NewRegistry()
	if _, err := r.Register(lifecycleDef(), SourceCode); !errors.Is(err, ErrInvalidParent) {
		t.Fatalf("child before parent: %v", err)
	}
	if _, err := r.Register(noteDef(), SourceCode); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Register(lifecycleDef(), SourceCode); err != nil {
		t.Fatal(err)
	}
	v2 := noteDef()
	v2.Version = 2
	if _, err := r.Register(v2, SourceRuntime); err != nil {
		t.Fatal(err)
	}

	parent, err := r.Parent("task-lifecycle", 1)
	if err != nil {
		t.Fatal(err)
	}
	if parent.Kind.Ref().String() != "note/2" {
		t.Fatalf("parent resolved to %s", parent.Kind.Ref())
	}
	if _, err := r.Parent("note", 1); !errors.Is(err, ErrInvalidParent) {
		t.Fatalf("parent of a root kind: %v", err)
	}
	children := r.Children("note")
	if len(children) != 1 || children[0].Kind.Ref().String() != "task-lifecycle/1" {
		t.Fatalf("children %v", children)
	}

	// No grandchildren.
	grand := lifecycleDef()
	grand.Name = "reminder"
	grand.Parent = "task-lifecycle"
	if _, err := r.Register(grand, SourceRuntime); !errors.Is(err, ErrInvalidParent) {
		t.Fatalf("grandchild: %v", err)
	}
	// Every version names the same parent.
	moved := lifecycleDef()
	moved.Version = 2
	moved.Parent = "bookmark"
	if _, err := r.Register(KindDef{
		Name: "bookmark", Version: 1, Schema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
		Lifecycle: Lifecycle{Mutability: Mutable, Retention: RetentionKeep},
	}, SourceRuntime); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Register(moved, SourceRuntime); !errors.Is(err, ErrInvalidParent) {
		t.Fatalf("parent change between versions: %v", err)
	}
	rooted := noteDef()
	rooted.Version = 3
	rooted.Parent = "bookmark"
	rooted.Cardinality = Many
	if _, err := r.Register(rooted, SourceRuntime); !errors.Is(err, ErrInvalidParent) {
		t.Fatalf("root kind turned child: %v", err)
	}
}

func TestRegistryValidateObject(t *testing.T) {
	r := NewRegistry()
	if _, err := r.Register(noteDef(), SourceCode); err != nil {
		t.Fatal(err)
	}
	o := newNoteObject(t, MustKind[note](noteDef()), note{Title: "x"})
	if err := r.ValidateObject(o); err != nil {
		t.Fatal(err)
	}
	o.KindVersion = 9
	if err := r.ValidateObject(o); !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("unknown version: %v", err)
	}
}

func TestRegistryConcurrent(t *testing.T) {
	r := NewRegistry()
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d := noteDef()
			d.Version = i%4 + 1
			if _, err := r.Register(d, SourceRuntime); err != nil {
				t.Error(err)
			}
			_ = r.Entries()
			_, _ = r.Latest("note")
		}()
	}
	wg.Wait()
	if got := r.Versions("note"); !slices.Equal(got, []int{1, 2, 3, 4}) {
		t.Fatalf("versions %v", got)
	}
}
