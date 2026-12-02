package objects

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
)

// HashAlgorithm identifies how a definition hash is computed: the RFC 8785
// (JCS) form of the JSON-encoded [KindDef], hashed with SHA-256 and written
// as lowercase hex.
const HashAlgorithm = "kind-jcs-sha256/1"

// ExtendsEdge is the implicit edge from a child-kind object to its parent
// object. A kind may not declare an edge with this name.
const ExtendsEdge = "extends"

// Wildcard as an edge target admits any kind.
const Wildcard = "*"

// Mutability says how objects of a kind change.
type Mutability string

const (
	// Mutable objects are updated in place.
	Mutable Mutability = "mutable"
	// Revisioned objects keep every revision.
	Revisioned Mutability = "revisioned"
	// AppendOnly objects are never changed after they are written.
	AppendOnly Mutability = "append_only"
)

// Cardinality bounds how many of something a source object may have.
type Cardinality string

const (
	One  Cardinality = "one"
	Many Cardinality = "many"
)

// RetentionKeep keeps objects until they are deleted.
const RetentionKeep = "keep"

const retentionTTLPrefix = "ttl:"

// KindDef is a kind definition: the wire form validated by [MetaSchema].
type KindDef struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
	// Parent makes this a child kind: its objects attach typed data to an
	// object of the parent kind through the implicit [ExtendsEdge].
	Parent string `json:"parent,omitempty"`
	// Cardinality is how many objects of this child kind one parent object
	// may have. It is required on a child kind and forbidden otherwise.
	Cardinality Cardinality `json:"cardinality,omitempty"`
	// Schema is the JSON Schema (draft 2020-12) of the object's data. Its
	// root is an object schema and every object schema in it is closed.
	Schema      json.RawMessage `json:"schema"`
	Lifecycle   Lifecycle       `json:"lifecycle"`
	Index       Index           `json:"index,omitzero"`
	Edges       []EdgeSpec      `json:"edges,omitempty"`
	Correlation CorrelationRule `json:"correlation,omitzero"`
}

// Lifecycle is a kind's mutability, retention and decay.
type Lifecycle struct {
	Mutability Mutability `json:"mutability"`
	// Retention is [RetentionKeep] or "ttl:<duration>", with a Go duration
	// such as "720h".
	Retention string `json:"retention"`
	// Decay is off when nil.
	Decay *Decay `json:"decay,omitempty"`
}

// TTL returns the retention time to live, or false for [RetentionKeep].
func (l Lifecycle) TTL() (time.Duration, bool) {
	s, ok := strings.CutPrefix(l.Retention, retentionTTLPrefix)
	if !ok {
		return 0, false
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, false
	}
	return d, true
}

// Decay lowers an object's relevance over time, down to Floor.
type Decay struct {
	// HalfLife is a Go duration, such as "168h".
	HalfLife string `json:"half_life"`
	// Floor is the lowest relevance factor, in [0, 1).
	Floor float64 `json:"floor"`
}

// Index names the data fields a store indexes. A field is a property path
// in the kind's schema, with nested properties separated by dots.
type Index struct {
	Filter   []string        `json:"filter,omitempty"`
	Fulltext []FulltextField `json:"fulltext,omitempty"`
	Embed    []string        `json:"embed,omitempty"`
}

// FulltextField is a full-text field with its ranking weight.
type FulltextField struct {
	Field  string  `json:"field"`
	Weight float64 `json:"weight"`
}

// EdgeSpec declares an outgoing edge a kind's objects may have.
type EdgeSpec struct {
	Name string `json:"name"`
	// Targets are kind names, or [Wildcard] alone for any kind.
	Targets []string `json:"targets"`
	// Cardinality is how many edges of this name one source object may have.
	Cardinality Cardinality `json:"cardinality"`
	// Inverse is the name the edge is read by from its target.
	Inverse string `json:"inverse,omitempty"`
	// Ordered edges keep a position; only for cardinality many.
	Ordered bool `json:"ordered,omitempty"`
	// Schema is the JSON Schema (draft 2020-12) of the edge's data, held
	// to the same rules as a kind's data schema: an object schema, closed
	// throughout. Without one, edges of this name carry no data.
	Schema json.RawMessage `json:"schema,omitempty"`
}

// AllowsTarget reports whether kind is a valid target of the edge.
func (e EdgeSpec) AllowsTarget(kind string) bool {
	return slices.Contains(e.Targets, Wildcard) || slices.Contains(e.Targets, kind)
}

// CorrelationRule lists the correlation IDs an object of the kind must carry
// and may carry. Any correlation ID in neither list is rejected.
type CorrelationRule struct {
	Required []CorrelationField `json:"required,omitempty"`
	Allowed  []CorrelationField `json:"allowed,omitempty"`
}

// Permits reports whether the field may be set.
func (r CorrelationRule) Permits(f CorrelationField) bool {
	return slices.Contains(r.Required, f) || slices.Contains(r.Allowed, f)
}

// KindRef names one version of a kind.
type KindRef struct {
	Name    string
	Version int
}

func (r KindRef) String() string { return fmt.Sprintf("%s/%d", r.Name, r.Version) }

// Ref returns the definition's name and version.
func (d KindDef) Ref() KindRef { return KindRef{d.Name, d.Version} }

// IsChild reports whether the definition is a child kind.
func (d KindDef) IsChild() bool { return d.Parent != "" }

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9]*([_-][a-z0-9]+)*$`)

// ValidName reports whether s is a valid kind or edge name.
func ValidName(s string) bool { return len(s) <= 64 && nameRE.MatchString(s) }

// ParseKindDef validates a JSON kind definition against [MetaSchema],
// decodes it strictly and checks it semantically (see [KindDef.Validate]).
func ParseKindDef(data []byte) (KindDef, error) {
	var d KindDef
	if err := checkMeta(data); err != nil {
		return KindDef{}, err
	}
	if err := decodeStrict(data, &d); err != nil {
		return KindDef{}, fmt.Errorf("kind definition: %w", err)
	}
	if _, err := d.check(); err != nil {
		return KindDef{}, err
	}
	return d, nil
}

// Validate checks the definition against [MetaSchema] and semantically: the
// schema compiles, its root is an object schema and every object schema in
// it is closed; a child kind names a parent other than itself and has a
// cardinality; index fields exist in the schema and are not repeated; edges
// have unique names other than [ExtendsEdge], well-formed targets, ordering
// only with cardinality many and, when they have one, a data schema held to
// the rules of the kind's schema; each correlation field appears once.
//
// Whether a parent is registered is a [Registry] check.
func (d KindDef) Validate() error {
	_, err := d.validate()
	return err
}

func (d KindDef) validate() (*jsonschema.Resolved, error) {
	raw, err := json.Marshal(d)
	if err != nil {
		return nil, fmt.Errorf("kind definition: %w", err)
	}
	if err := checkMeta(raw); err != nil {
		return nil, err
	}
	return d.check()
}

func checkMeta(data []byte) error {
	rs, err := metaSchema.get()
	if err != nil {
		return err
	}
	if err := validateInstance(rs, data); err != nil {
		return fmt.Errorf("kind definition: %w", err)
	}
	return nil
}

// check runs the semantic checks and returns the compiled data schema.
func (d KindDef) check() (*jsonschema.Resolved, error) {
	ref := d.Ref().String()
	fail := func(format string, args ...any) error {
		return fmt.Errorf("kind %s: %s", ref, fmt.Sprintf(format, args...))
	}
	if !ValidName(d.Name) {
		return nil, fail("invalid name %q", d.Name)
	}
	if d.Version < 1 {
		return nil, fail("version must be at least 1")
	}
	switch {
	case d.Parent != "" && !ValidName(d.Parent):
		return nil, fail("invalid parent %q", d.Parent)
	case d.Parent == d.Name:
		return nil, fail("a kind cannot be its own parent")
	case d.Parent != "" && d.Cardinality == "":
		return nil, fail("child kind needs a cardinality")
	case d.Parent == "" && d.Cardinality != "":
		return nil, fail("cardinality is only for child kinds")
	case d.Cardinality != "" && d.Cardinality != One && d.Cardinality != Many:
		return nil, fail("invalid cardinality %q", d.Cardinality)
	}

	if err := checkLifecycle(d.Lifecycle); err != nil {
		return nil, fail("%v", err)
	}

	root, rs, err := checkDataSchema(d.Schema)
	if err != nil {
		return nil, fail("%v", err)
	}
	if err := checkIndex(root, d.Index); err != nil {
		return nil, fail("%v", err)
	}
	if _, err := checkEdges(d.Edges); err != nil {
		return nil, fail("%v", err)
	}
	if err := checkCorrelationRule(d.Correlation); err != nil {
		return nil, fail("%v", err)
	}
	return rs, nil
}

func checkLifecycle(l Lifecycle) error {
	switch l.Mutability {
	case Mutable, Revisioned, AppendOnly:
	default:
		return fmt.Errorf("lifecycle: invalid mutability %q", l.Mutability)
	}
	if l.Retention != RetentionKeep {
		s, ok := strings.CutPrefix(l.Retention, retentionTTLPrefix)
		if !ok {
			return fmt.Errorf("lifecycle: retention must be %q or \"ttl:<duration>\"", RetentionKeep)
		}
		if d, err := time.ParseDuration(s); err != nil || d <= 0 {
			return fmt.Errorf("lifecycle: retention ttl %q is not a positive duration", s)
		}
	}
	if l.Decay != nil {
		if d, err := time.ParseDuration(l.Decay.HalfLife); err != nil || d <= 0 {
			return fmt.Errorf("lifecycle: decay half_life %q is not a positive duration", l.Decay.HalfLife)
		}
		if l.Decay.Floor < 0 || l.Decay.Floor >= 1 {
			return errors.New("lifecycle: decay floor must be in [0, 1)")
		}
	}
	return nil
}

func checkDataSchema(raw json.RawMessage) (map[string]any, *jsonschema.Resolved, error) {
	if len(raw) == 0 {
		return nil, nil, errors.New("schema is required")
	}
	if _, err := canonicalJSON(raw); err != nil {
		return nil, nil, fmt.Errorf("schema: %w", err)
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, nil, fmt.Errorf("schema must be a JSON object: %w", err)
	}
	if v, ok := root["$schema"]; ok && v != draft202012 {
		return nil, nil, fmt.Errorf("schema: $schema must be %q", draft202012)
	}
	if !hasType(root, "object") {
		return nil, nil, errors.New(`schema: root must have "type": "object"`)
	}
	if err := checkClosed("#", root); err != nil {
		return nil, nil, err
	}
	rs, err := compileSchema(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("schema: %w", err)
	}
	return root, rs, nil
}

func hasType(s map[string]any, want string) bool {
	switch t := s["type"].(type) {
	case string:
		return t == want
	case []any:
		return slices.Contains(t, any(want))
	}
	return false
}

// checkClosed requires every object schema reachable through properties,
// patternProperties, additionalProperties, items, prefixItems and $defs to be
// closed: additionalProperties false or a non-empty schema, or
// unevaluatedProperties false. Combinators (allOf, anyOf, oneOf, not,
// if/then/else) are not inspected; a schema that uses them should close the
// object that contains them.
func checkClosed(path string, s any) error {
	m, ok := s.(map[string]any)
	if !ok {
		return nil
	}
	if hasType(m, "object") || m["properties"] != nil {
		if !isClosed(m) {
			return fmt.Errorf("schema %s: object schema must set additionalProperties to false or a schema, or unevaluatedProperties to false", path)
		}
	}
	for _, kw := range []string{"properties", "patternProperties", "$defs"} {
		children, _ := m[kw].(map[string]any)
		for _, k := range sortedKeys(children) {
			if err := checkClosed(path+"/"+kw+"/"+k, children[k]); err != nil {
				return err
			}
		}
	}
	for _, kw := range []string{"additionalProperties", "items", "contains"} {
		if err := checkClosed(path+"/"+kw, m[kw]); err != nil {
			return err
		}
	}
	if items, ok := m["prefixItems"].([]any); ok {
		for i, it := range items {
			if err := checkClosed(fmt.Sprintf("%s/prefixItems/%d", path, i), it); err != nil {
				return err
			}
		}
	}
	return nil
}

func isClosed(m map[string]any) bool {
	if v, ok := m["unevaluatedProperties"].(bool); ok && !v {
		return true
	}
	switch v := m["additionalProperties"].(type) {
	case bool:
		return !v
	case map[string]any:
		return len(v) > 0
	}
	return false
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// schemaField finds a dotted property path in a schema's properties.
func schemaField(root map[string]any, path string) bool {
	cur := root
	for seg := range strings.SplitSeq(path, ".") {
		props, _ := cur["properties"].(map[string]any)
		next, ok := props[seg].(map[string]any)
		if !ok {
			return false
		}
		cur = next
	}
	return true
}

func checkIndex(root map[string]any, ix Index) error {
	check := func(list string, fields []string) error {
		seen := map[string]bool{}
		for _, f := range fields {
			if seen[f] {
				return fmt.Errorf("index %s: field %q listed twice", list, f)
			}
			seen[f] = true
			if !schemaField(root, f) {
				return fmt.Errorf("index %s: field %q is not a property in the schema", list, f)
			}
		}
		return nil
	}
	if err := check("filter", ix.Filter); err != nil {
		return err
	}
	ft := make([]string, len(ix.Fulltext))
	for i, f := range ix.Fulltext {
		if f.Weight <= 0 {
			return fmt.Errorf("index fulltext: field %q needs a positive weight", f.Field)
		}
		ft[i] = f.Field
	}
	if err := check("fulltext", ft); err != nil {
		return err
	}
	return check("embed", ix.Embed)
}

// checkEdges checks the edge specs and returns the compiled data schema of
// each edge that has one.
func checkEdges(edges []EdgeSpec) (map[string]*jsonschema.Resolved, error) {
	schemas := map[string]*jsonschema.Resolved{}
	if err := checkEdgeSpecs(edges, schemas); err != nil {
		return nil, err
	}
	return schemas, nil
}

func checkEdgeSpecs(edges []EdgeSpec, schemas map[string]*jsonschema.Resolved) error {
	seen := map[string]bool{}
	for _, e := range edges {
		if !ValidName(e.Name) {
			return fmt.Errorf("edge: invalid name %q", e.Name)
		}
		if e.Name == ExtendsEdge {
			return fmt.Errorf("edge: %q is reserved for child kinds", ExtendsEdge)
		}
		if seen[e.Name] {
			return fmt.Errorf("edge %s: declared twice", e.Name)
		}
		seen[e.Name] = true
		if len(e.Targets) == 0 {
			return fmt.Errorf("edge %s: needs at least one target", e.Name)
		}
		targets := map[string]bool{}
		for _, t := range e.Targets {
			if t == Wildcard && len(e.Targets) > 1 {
				return fmt.Errorf("edge %s: %q must be the only target", e.Name, Wildcard)
			}
			if t != Wildcard && !ValidName(t) {
				return fmt.Errorf("edge %s: invalid target %q", e.Name, t)
			}
			if targets[t] {
				return fmt.Errorf("edge %s: target %q listed twice", e.Name, t)
			}
			targets[t] = true
		}
		switch e.Cardinality {
		case One:
			if e.Ordered {
				return fmt.Errorf("edge %s: ordered needs cardinality many", e.Name)
			}
		case Many:
		default:
			return fmt.Errorf("edge %s: invalid cardinality %q", e.Name, e.Cardinality)
		}
		if e.Inverse != "" && !ValidName(e.Inverse) {
			return fmt.Errorf("edge %s: invalid inverse %q", e.Name, e.Inverse)
		}
		if len(e.Schema) > 0 {
			_, rs, err := checkDataSchema(e.Schema)
			if err != nil {
				return fmt.Errorf("edge %s: %v", e.Name, err)
			}
			schemas[e.Name] = rs
		}
	}
	return nil
}

func checkCorrelationRule(r CorrelationRule) error {
	seen := map[CorrelationField]bool{}
	for _, f := range slices.Concat(r.Required, r.Allowed) {
		if !slices.Contains(CorrelationFields(), f) {
			return fmt.Errorf("correlation: unknown field %q", f)
		}
		if seen[f] {
			return fmt.Errorf("correlation: field %q listed twice", f)
		}
		seen[f] = true
	}
	return nil
}

// Hash validates the definition and returns its definition hash
// ([HashAlgorithm]). Key order, whitespace and empty lists do not change it;
// any change of content does.
func (d KindDef) Hash() (string, error) {
	if err := d.Validate(); err != nil {
		return "", err
	}
	return d.hash()
}

func (d KindDef) hash() (string, error) {
	raw, err := json.Marshal(d.normalized())
	if err != nil {
		return "", err
	}
	canonical, err := canonicalJSON(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// normalized drops empty lists so that absent and empty hash alike.
func (d KindDef) normalized() KindDef {
	d = d.clone()
	if len(d.Index.Filter) == 0 {
		d.Index.Filter = nil
	}
	if len(d.Index.Fulltext) == 0 {
		d.Index.Fulltext = nil
	}
	if len(d.Index.Embed) == 0 {
		d.Index.Embed = nil
	}
	if len(d.Edges) == 0 {
		d.Edges = nil
	}
	for i := range d.Edges {
		if len(d.Edges[i].Schema) == 0 {
			d.Edges[i].Schema = nil
		}
	}
	if len(d.Correlation.Required) == 0 {
		d.Correlation.Required = nil
	}
	if len(d.Correlation.Allowed) == 0 {
		d.Correlation.Allowed = nil
	}
	return d
}

// clone returns a deep copy, so a caller cannot change a registered
// definition through shared slices.
func (d KindDef) clone() KindDef {
	d.Schema = slices.Clone(d.Schema)
	if d.Lifecycle.Decay != nil {
		decay := *d.Lifecycle.Decay
		d.Lifecycle.Decay = &decay
	}
	d.Index.Filter = slices.Clone(d.Index.Filter)
	d.Index.Fulltext = slices.Clone(d.Index.Fulltext)
	d.Index.Embed = slices.Clone(d.Index.Embed)
	if d.Edges != nil {
		edges := make([]EdgeSpec, len(d.Edges))
		for i, e := range d.Edges {
			e.Targets = slices.Clone(e.Targets)
			e.Schema = slices.Clone(e.Schema)
			edges[i] = e
		}
		d.Edges = edges
	}
	d.Correlation.Required = slices.Clone(d.Correlation.Required)
	d.Correlation.Allowed = slices.Clone(d.Correlation.Allowed)
	return d
}
