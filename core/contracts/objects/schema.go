package objects

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
)

const (
	// MetaSchemaVersion names the kind-definition meta-schema.
	MetaSchemaVersion = "kind/1"
	// EnvelopeSchemaVersion names the object envelope schema.
	EnvelopeSchemaVersion = "object/1"

	draft202012 = "https://json-schema.org/draft/2020-12/schema"
)

//go:embed schemas/*.json
var schemaFS embed.FS

// MetaSchema returns a copy of the JSON Schema that every kind definition
// must satisfy (schemas/kind-1.json).
func MetaSchema() []byte { return mustRead("schemas/kind-1.json") }

// EnvelopeSchema returns a copy of the JSON Schema of the object envelope
// (schemas/object-1.json).
func EnvelopeSchema() []byte { return mustRead("schemas/object-1.json") }

func mustRead(path string) []byte {
	b, err := schemaFS.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return b
}

type lazySchema struct {
	once     sync.Once
	path     string
	resolved *jsonschema.Resolved
	err      error
}

func (l *lazySchema) get() (*jsonschema.Resolved, error) {
	l.once.Do(func() { l.resolved, l.err = compileSchema(mustRead(l.path)) })
	return l.resolved, l.err
}

var (
	metaSchema     = &lazySchema{path: "schemas/kind-1.json"}
	envelopeSchema = &lazySchema{path: "schemas/object-1.json"}
)

// compileSchema resolves a JSON Schema document. Remote references cannot be
// resolved: there is no loader.
func compileSchema(raw []byte) (*jsonschema.Resolved, error) {
	var s jsonschema.Schema
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := d.Decode(&s); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	return s.Resolve(nil)
}

// validateInstance checks data against a resolved schema. data passes
// through the canonicalizer first, which rejects duplicate keys and unsafe
// numbers before native decoding could hide them.
func validateInstance(rs *jsonschema.Resolved, data []byte) error {
	canonical, err := canonicalJSON(data)
	if err != nil {
		return err
	}
	var value any
	if err := json.Unmarshal(canonical, &value); err != nil {
		return err
	}
	return rs.Validate(value)
}
