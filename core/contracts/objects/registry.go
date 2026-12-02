package objects

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sync"
)

// Source says where a kind definition came from.
type Source string

const (
	// SourceCode is a kind defined in Go, with a Go type.
	SourceCode Source = "code"
	// SourceRuntime is a kind registered at run time, with no Go type.
	SourceRuntime Source = "runtime"
)

var (
	// ErrConflict reports a second, different definition for a name and
	// version that is already registered.
	ErrConflict = errors.New("conflicting kind definition")
	// ErrUnknownKind reports a kind or version that is not registered.
	ErrUnknownKind = errors.New("unknown kind")
	// ErrInvalidParent reports a child kind whose parent is not registered,
	// is itself a child kind, or differs between versions of the kind.
	ErrInvalidParent = errors.New("invalid parent kind")
)

// Entry is a registered kind.
type Entry struct {
	Kind   *Compiled
	Source Source
}

// Registry holds code kinds and runtime kinds side by side in memory. It is
// safe for concurrent use. It holds no storage.
type Registry struct {
	mu    sync.RWMutex
	kinds map[string]map[int]Entry
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{kinds: map[string]map[int]Entry{}}
}

// Register validates and adds a definition. Registering the same name and
// version again with an identical definition (the same hash) returns the
// existing entry, whatever its source; a different definition fails with
// [ErrConflict].
//
// A child kind's parent must already be registered (any version) and must
// not itself be a child kind; every version of a kind names the same parent.
func (r *Registry) Register(def KindDef, src Source) (Entry, error) {
	if src != SourceCode && src != SourceRuntime {
		return Entry{}, fmt.Errorf("invalid source %q", src)
	}
	c, err := Compile(def)
	if err != nil {
		return Entry{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	versions := r.kinds[def.Name]
	if existing, ok := versions[def.Version]; ok {
		if existing.Kind.hash == c.hash {
			return existing, nil
		}
		return Entry{}, fmt.Errorf("%w: %s is registered with hash %s, not %s", ErrConflict, c.Ref(), existing.Kind.hash, c.hash)
	}
	// All versions agree on the parent, so checking one is enough. It also
	// keeps a root kind from becoming a child once it may have children.
	for _, e := range versions {
		if e.Kind.def.Parent != def.Parent {
			return Entry{}, fmt.Errorf("%w: %s names parent %q, other versions name %q", ErrInvalidParent, c.Ref(), def.Parent, e.Kind.def.Parent)
		}
	}
	if def.Parent != "" {
		parent, ok := r.latest(def.Parent)
		if !ok {
			return Entry{}, fmt.Errorf("%w: %s: parent %q is not registered", ErrInvalidParent, c.Ref(), def.Parent)
		}
		if parent.Kind.def.IsChild() {
			return Entry{}, fmt.Errorf("%w: %s: parent %q is itself a child kind", ErrInvalidParent, c.Ref(), def.Parent)
		}
	}
	if versions == nil {
		versions = map[int]Entry{}
		r.kinds[def.Name] = versions
	}
	e := Entry{Kind: c, Source: src}
	versions[def.Version] = e
	return e, nil
}

// Lookup returns one version of a kind.
func (r *Registry) Lookup(name string, version int) (Entry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.kinds[name][version]
	if !ok {
		return Entry{}, fmt.Errorf("%w: %s", ErrUnknownKind, KindRef{name, version})
	}
	return e, nil
}

// Latest returns the highest registered version of a kind.
func (r *Registry) Latest(name string) (Entry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.latest(name)
	if !ok {
		return Entry{}, fmt.Errorf("%w: %s", ErrUnknownKind, name)
	}
	return e, nil
}

func (r *Registry) latest(name string) (Entry, bool) {
	var best Entry
	found := false
	for v, e := range r.kinds[name] {
		if !found || v > best.Kind.def.Version {
			best, found = e, true
		}
	}
	return best, found
}

// Versions returns the registered versions of a kind in ascending order.
func (r *Registry) Versions(name string) []int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	vs := make([]int, 0, len(r.kinds[name]))
	for v := range r.kinds[name] {
		vs = append(vs, v)
	}
	slices.Sort(vs)
	return vs
}

// Entries returns every registered kind, ordered by name then version.
func (r *Registry) Entries() []Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Entry
	for _, versions := range r.kinds {
		for _, e := range versions {
			out = append(out, e)
		}
	}
	sortEntries(out)
	return out
}

// Parent resolves a child kind to the latest registered version of its
// parent. It fails with [ErrInvalidParent] for a kind that is not a child.
func (r *Registry) Parent(name string, version int) (Entry, error) {
	child, err := r.Lookup(name, version)
	if err != nil {
		return Entry{}, err
	}
	if !child.Kind.def.IsChild() {
		return Entry{}, fmt.Errorf("%w: %s is not a child kind", ErrInvalidParent, child.Kind.Ref())
	}
	return r.Latest(child.Kind.def.Parent)
}

// Children returns every registered version of every child kind of parent,
// ordered by name then version.
func (r *Registry) Children(parent string) []Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Entry
	for _, versions := range r.kinds {
		for _, e := range versions {
			if e.Kind.def.Parent == parent {
				out = append(out, e)
			}
		}
	}
	sortEntries(out)
	return out
}

// ValidateObject looks up the object's kind and version and validates the
// object against it ([Compiled.ValidateObject]).
func (r *Registry) ValidateObject(o Object) error {
	e, err := r.Lookup(o.Kind, o.KindVersion)
	if err != nil {
		return err
	}
	return e.Kind.ValidateObject(o)
}

func sortEntries(es []Entry) {
	slices.SortFunc(es, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(a.Kind.def.Name, b.Kind.def.Name), cmp.Compare(a.Kind.def.Version, b.Kind.def.Version))
	})
}
