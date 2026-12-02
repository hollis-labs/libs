package objects

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
)

// ErrKindMismatch reports an object whose kind, version or definition hash
// does not match the kind it is checked against.
var ErrKindMismatch = errors.New("object does not match kind")

// Compiled is a validated kind definition with its hash and compiled data
// schema. It is immutable and safe for concurrent use.
type Compiled struct {
	def    KindDef
	hash   string
	schema *jsonschema.Resolved
	// edgeSchemas holds the compiled data schema of each edge that has one.
	edgeSchemas map[string]*jsonschema.Resolved
}

// Compile validates a definition and prepares it for validating data.
func Compile(def KindDef) (*Compiled, error) {
	def = def.clone()
	rs, err := def.validate()
	if err != nil {
		return nil, err
	}
	edges, err := checkEdges(def.Edges)
	if err != nil {
		return nil, fmt.Errorf("kind %s: %w", def.Ref(), err)
	}
	h, err := def.hash()
	if err != nil {
		return nil, err
	}
	return &Compiled{def: def, hash: h, schema: rs, edgeSchemas: edges}, nil
}

// Def returns a copy of the definition.
func (c *Compiled) Def() KindDef { return c.def.clone() }

// Ref returns the kind's name and version.
func (c *Compiled) Ref() KindRef { return c.def.Ref() }

// Hash returns the definition hash.
func (c *Compiled) Hash() string { return c.hash }

// Edge returns the edge spec with the given name.
func (c *Compiled) Edge(name string) (EdgeSpec, bool) {
	for _, e := range c.def.Edges {
		if e.Name == name {
			e.Targets = append([]string(nil), e.Targets...)
			e.Schema = append(json.RawMessage(nil), e.Schema...)
			return e, true
		}
	}
	return EdgeSpec{}, false
}

// ValidateData checks data against the kind's schema. Unknown properties,
// duplicate keys and unsafe numbers are rejected.
func (c *Compiled) ValidateData(data []byte) error {
	if err := validateInstance(c.schema, data); err != nil {
		return fmt.Errorf("%s data: %w", c.Ref(), err)
	}
	return nil
}

// ValidateEdgeData checks the data of an edge of the given name against the
// edge's data schema. Empty data (absent, or JSON null) stands for no data:
// it is valid on an edge without a schema and is checked as {} on an edge
// with one, so a schema with required properties refuses it. Data on an
// edge without a schema is refused. Unknown properties, duplicate keys and
// unsafe numbers are rejected.
func (c *Compiled) ValidateEdgeData(name string, data []byte) error {
	spec, ok := c.Edge(name)
	if !ok {
		return fmt.Errorf("%s declares no edge %q", c.Ref(), name)
	}
	none := len(bytes.TrimSpace(data)) == 0 || string(bytes.TrimSpace(data)) == "null"
	rs := c.edgeSchemas[spec.Name]
	switch {
	case rs == nil && none:
		return nil
	case rs == nil:
		return fmt.Errorf("%s edge %s: takes no data", c.Ref(), name)
	case none:
		data = []byte("{}")
	}
	if err := validateInstance(rs, data); err != nil {
		return fmt.Errorf("%s edge %s data: %w", c.Ref(), name, err)
	}
	return nil
}

// ValidateObject checks the envelope ([Object.Validate]), that the object
// names this kind, version and definition hash, that its correlation IDs
// follow the kind's rule, and its data ([Compiled.ValidateData]).
func (c *Compiled) ValidateObject(o Object) error {
	if err := o.Validate(); err != nil {
		return err
	}
	if o.Kind != c.def.Name || o.KindVersion != c.def.Version {
		return fmt.Errorf("%w: object is %s, kind is %s", ErrKindMismatch, o.KindRef(), c.Ref())
	}
	if o.SchemaHash != c.hash {
		return fmt.Errorf("%w: schema_hash %s is not the hash of %s", ErrKindMismatch, o.SchemaHash, c.Ref())
	}
	if err := c.checkCorrelation(o.Correlation); err != nil {
		return err
	}
	return c.ValidateData(o.Data)
}

func (c *Compiled) checkCorrelation(corr Correlation) error {
	rule := c.def.Correlation
	for _, f := range CorrelationFields() {
		set := corr.Get(f) != ""
		switch {
		case !set && containsField(rule.Required, f):
			return fmt.Errorf("%s: correlation %s is required", c.Ref(), f)
		case set && !rule.Permits(f):
			return fmt.Errorf("%s: correlation %s is not allowed", c.Ref(), f)
		}
	}
	return nil
}

func containsField(list []CorrelationField, f CorrelationField) bool {
	for _, x := range list {
		if x == f {
			return true
		}
	}
	return false
}
