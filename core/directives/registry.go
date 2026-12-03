package directives

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// RegistryVersion is the format version of a [Registry] document.
const RegistryVersion = 1

// StructureRole binds a structure command to what it does.
type StructureRole string

const (
	RoleTopic        StructureRole = "topic"
	RoleContextStart StructureRole = "context_start"
	RoleContextEnd   StructureRole = "context_end"
	RoleZoom         StructureRole = "zoom"
	RoleZoomOut      StructureRole = "zoom_out"
)

// ArgType is the type an argument value must parse as. Values are always
// reported as strings.
type ArgType string

const (
	// ArgString accepts any value. It is the type when none is set.
	ArgString ArgType = "string"
	// ArgInt accepts a base-10 integer.
	ArgInt ArgType = "int"
	// ArgNumber accepts a decimal number.
	ArgNumber ArgType = "number"
	// ArgBool accepts true or false.
	ArgBool ArgType = "bool"
)

// Registry is the set of commands a parse knows.
type Registry struct {
	// Version is the registry format version, [RegistryVersion].
	Version  int       `json:"version"`
	Commands []Command `json:"commands"`
}

// Command defines one command.
type Command struct {
	// Name is the canonical command name: [a-z][a-z0-9_-]*.
	Name string `json:"name"`
	// Aliases are other names for the command, resolved to Name.
	Aliases  []string `json:"aliases,omitempty"`
	Category Category `json:"category"`
	// Structure is required for, and only allowed on, a structure command.
	Structure StructureRole `json:"structure,omitempty"`
	// Args declares the command's arguments. A command without it takes no
	// arguments: key=value text after it is prompt.
	Args *ArgSchema `json:"args,omitempty"`
	// Description says what the command means, for agent instructions and
	// autocomplete.
	Description string `json:"description,omitempty"`
	// MapsTo is an opaque string for the consumer (for example a recipe
	// name). The parser copies it to the directive.
	MapsTo string `json:"maps_to,omitempty"`
	// Disabled removes the command, typically in an override: its lines
	// parse as unknown commands.
	Disabled bool `json:"disabled,omitempty"`
}

// ArgSchema declares a command's arguments.
type ArgSchema struct {
	Keys []Arg `json:"keys,omitempty"`
	// Open accepts any key=value pair (config commands use it).
	Open bool `json:"open,omitempty"`
}

// Arg declares one argument.
type Arg struct {
	Name        string   `json:"name"`
	Type        ArgType  `json:"type,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Description string   `json:"description,omitempty"`
}

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

const maxNameLen = 64

func validName(s string) bool { return len(s) <= maxNameLen && nameRE.MatchString(s) }

//go:embed default-registry.json
var defaultRegistryJSON []byte

// DefaultRegistry returns a fresh copy of the default registry: the
// structure commands topic (alias new-topic), context_start, context_end,
// zoom and zoom_out; config; the meta command retry; and the actions note,
// todo, idea, follow-up, question, draft, wiki, remind, extract and adr.
func DefaultRegistry() Registry {
	r, err := ParseRegistryJSON(defaultRegistryJSON)
	if err != nil {
		panic("directives: default registry: " + err.Error())
	}
	return r
}

// DefaultRegistryJSON returns a copy of the default registry document.
func DefaultRegistryJSON() []byte { return slices.Clone(defaultRegistryJSON) }

// ParseRegistryJSON decodes and validates a registry, rejecting unknown
// fields.
func ParseRegistryJSON(data []byte) (Registry, error) {
	var r Registry
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&r); err != nil {
		return Registry{}, fmt.Errorf("registry: %w", err)
	}
	if _, err := d.Token(); err != io.EOF {
		return Registry{}, errors.New("registry: unexpected data after JSON value")
	}
	if err := r.Validate(); err != nil {
		return Registry{}, err
	}
	return r, nil
}

// ParseRegistryYAML decodes and validates a registry written in YAML. It
// reads a subset: block mappings and sequences, flow sequences of scalars,
// plain, single- and double-quoted scalars and comments. Anchors, aliases,
// tags, block scalars and multi-line plain scalars are rejected.
func ParseRegistryYAML(data []byte) (Registry, error) {
	v, err := parseYAML(data)
	if err != nil {
		return Registry{}, fmt.Errorf("registry: yaml: %w", err)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return Registry{}, fmt.Errorf("registry: yaml: %w", err)
	}
	return ParseRegistryJSON(raw)
}

// Merge returns base with each override's commands layered on it in order:
// a command replaces the command of the same name, a new name is appended.
// The result is not validated; call [Registry.Validate].
func Merge(base Registry, overrides ...Registry) Registry {
	out := Registry{Version: base.Version, Commands: slices.Clone(base.Commands)}
	for _, o := range overrides {
		for _, c := range o.Commands {
			if i := slices.IndexFunc(out.Commands, func(x Command) bool { return x.Name == c.Name }); i >= 0 {
				out.Commands[i] = c
			} else {
				out.Commands = append(out.Commands, c)
			}
		}
	}
	return out
}

// Validate checks the registry: the format version, command and argument
// names, categories, structure roles, argument types, and that no two
// enabled commands share a name or alias.
func (r Registry) Validate() error {
	if r.Version != RegistryVersion {
		return fmt.Errorf("registry: version %d, want %d", r.Version, RegistryVersion)
	}
	var errs []error
	seen := map[string]string{}
	claim := func(name, owner string) {
		if prev, ok := seen[name]; ok {
			errs = append(errs, fmt.Errorf("registry: %q is claimed by both %q and %q", name, prev, owner))
			return
		}
		seen[name] = owner
	}
	for _, c := range r.Commands {
		if err := c.validate(); err != nil {
			errs = append(errs, err)
			continue
		}
		if c.Disabled {
			continue
		}
		claim(c.Name, c.Name)
		for _, a := range c.Aliases {
			claim(a, c.Name)
		}
	}
	return errors.Join(errs...)
}

func (c Command) validate() error {
	if !validName(c.Name) {
		return fmt.Errorf("registry: command name %q: want [a-z][a-z0-9_-]*, at most %d bytes", c.Name, maxNameLen)
	}
	for _, a := range c.Aliases {
		if !validName(a) {
			return fmt.Errorf("registry: %s: alias %q is not a valid name", c.Name, a)
		}
	}
	switch c.Category {
	case Structure:
		switch c.Structure {
		case RoleTopic, RoleContextStart, RoleContextEnd, RoleZoom, RoleZoomOut:
		default:
			return fmt.Errorf("registry: %s: structure command needs a structure role, got %q", c.Name, c.Structure)
		}
	case Action, Config, Meta:
		if c.Structure != "" {
			return fmt.Errorf("registry: %s: structure role on a %s command", c.Name, c.Category)
		}
	default:
		return fmt.Errorf("registry: %s: unknown category %q", c.Name, c.Category)
	}
	if c.Args != nil {
		names := map[string]bool{}
		for _, a := range c.Args.Keys {
			if !validName(a.Name) {
				return fmt.Errorf("registry: %s: argument name %q is not a valid name", c.Name, a.Name)
			}
			if names[a.Name] {
				return fmt.Errorf("registry: %s: argument %q declared twice", c.Name, a.Name)
			}
			names[a.Name] = true
			for k, e := range a.Enum {
				if slices.Contains(a.Enum[:k], e) {
					return fmt.Errorf("registry: %s: argument %s: enum value %q listed twice", c.Name, a.Name, e)
				}
			}
			switch a.Type {
			case "", ArgString, ArgInt, ArgNumber, ArgBool:
			default:
				return fmt.Errorf("registry: %s: argument %s: unknown type %q", c.Name, a.Name, a.Type)
			}
		}
	}
	return nil
}

// arg returns the declared argument named key.
func (s *ArgSchema) arg(key string) (Arg, bool) {
	if s == nil {
		return Arg{}, false
	}
	for _, a := range s.Keys {
		if a.Name == key {
			return a, true
		}
	}
	return Arg{}, false
}

// check reports whether v is a valid value for the argument.
func (a Arg) check(v string) bool {
	if len(a.Enum) > 0 && !slices.Contains(a.Enum, v) {
		return false
	}
	switch a.Type {
	case ArgInt:
		_, err := strconv.ParseInt(v, 10, 64)
		return err == nil
	case ArgNumber:
		if strings.ContainsAny(v, "xXpP_") { // no hex floats or digit separators
			return false
		}
		_, err := strconv.ParseFloat(v, 64)
		return err == nil && !strings.EqualFold(v, "nan") && !strings.Contains(strings.ToLower(v), "inf")
	case ArgBool:
		return v == "true" || v == "false"
	}
	return true
}

// index is a registry compiled for lookup. Building it never fails: invalid
// or conflicting entries are skipped (first claim wins) and reported.
type index struct {
	byName map[string]*Command
}

func newIndex(r Registry) (index, []string) {
	ix := index{byName: map[string]*Command{}}
	var problems []string
	for i := range r.Commands {
		c := &r.Commands[i]
		if err := c.validate(); err != nil {
			problems = append(problems, err.Error())
			continue
		}
		if c.Disabled {
			continue
		}
		for _, n := range append([]string{c.Name}, c.Aliases...) {
			if prev, ok := ix.byName[n]; ok {
				problems = append(problems, fmt.Sprintf("registry: %q is claimed by both %q and %q; %q kept", n, prev.Name, c.Name, prev.Name))
				continue
			}
			ix.byName[n] = c
		}
	}
	return ix, problems
}
