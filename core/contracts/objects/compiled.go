package objects

import (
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
}

// Compile validates a definition and prepares it for validating data.
func Compile(def KindDef) (*Compiled, error) {
	def = def.clone()
	rs, err := def.validate()
	if err != nil {
		return nil, err
	}
	h, err := def.hash()
	if err != nil {
		return nil, err
	}
	return &Compiled{def: def, hash: h, schema: rs}, nil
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
