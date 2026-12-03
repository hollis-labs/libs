package directive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/cyberphone/json-canonicalization/go/src/webpki.org/jsoncanonicalizer"
	"github.com/google/jsonschema-go/jsonschema"
)

// HashAlgorithm names how [Hash] is computed.
const HashAlgorithm = "sha256-jcs"

// Hash returns the definition hash of the contract: the lowercase hex
// SHA-256 of the JCS (RFC 8785) form of the schema document.
func Hash() string {
	c, err := jsoncanonicalizer.Transform(schema)
	if err != nil {
		panic("directive: schema: " + err.Error())
	}
	h := sha256.Sum256(c)
	return hex.EncodeToString(h[:])
}

// Definitions that can be validated on their own.
const (
	DefResult     = "result"
	DefDirective  = "directive"
	DefSegment    = "segment"
	DefDiagnostic = "diagnostic"
	DefRegistry   = "registry"
	DefCommand    = "command"
)

type compiled struct {
	once sync.Once
	rs   *jsonschema.Resolved
	err  error
}

var (
	compiledMu sync.Mutex
	compiledBy = map[string]*compiled{}
)

// resolved compiles the schema rooted at one definition of the document.
func resolved(def string) (*jsonschema.Resolved, error) {
	compiledMu.Lock()
	c := compiledBy[def]
	if c == nil {
		c = &compiled{}
		compiledBy[def] = c
	}
	compiledMu.Unlock()
	c.once.Do(func() {
		var doc map[string]json.RawMessage
		if c.err = json.Unmarshal(schema, &doc); c.err != nil {
			return
		}
		var defs map[string]json.RawMessage
		if c.err = json.Unmarshal(doc["$defs"], &defs); c.err != nil {
			return
		}
		if _, ok := defs[def]; !ok {
			c.err = fmt.Errorf("directive: no definition %q", def)
			return
		}
		root, err := json.Marshal(map[string]any{
			"$schema": "https://json-schema.org/draft/2020-12/schema",
			"$ref":    "#/$defs/" + def,
			"$defs":   doc["$defs"],
		})
		if err != nil {
			c.err = err
			return
		}
		var s jsonschema.Schema
		if c.err = json.Unmarshal(root, &s); c.err != nil {
			return
		}
		c.rs, c.err = s.Resolve(nil)
	})
	return c.rs, c.err
}

// ValidateJSON checks JSON data against one definition of the schema
// (DefResult, DefDirective, ...). Duplicate object keys are rejected.
func ValidateJSON(def string, data []byte) error {
	rs, err := resolved(def)
	if err != nil {
		return err
	}
	if !json.Valid(data) {
		return fmt.Errorf("directive %s: invalid JSON", def)
	}
	if _, err := jsoncanonicalizer.Transform(data); err != nil {
		return fmt.Errorf("directive %s: %w", def, err)
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("directive %s: %w", def, err)
	}
	if err := rs.Validate(v); err != nil {
		return fmt.Errorf("directive %s: %w", def, err)
	}
	return nil
}

func parse[T any](def string, data []byte) (T, error) {
	var out T
	if err := ValidateJSON(def, data); err != nil {
		return out, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&out); err != nil {
		return out, fmt.Errorf("directive %s: %w", def, err)
	}
	if _, err := d.Token(); err != io.EOF {
		return out, fmt.Errorf("directive %s: unexpected data after JSON value", def)
	}
	return out, nil
}

func validate(def string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("directive %s: %w", def, err)
	}
	return ValidateJSON(def, raw)
}

// ParseResult validates and decodes a parse result strictly.
func ParseResult(data []byte) (Result, error) { return parse[Result](DefResult, data) }

// ParseDirective validates and decodes one directive strictly.
func ParseDirective(data []byte) (Directive, error) { return parse[Directive](DefDirective, data) }

// ParseSegment validates and decodes one segment strictly.
func ParseSegment(data []byte) (Segment, error) { return parse[Segment](DefSegment, data) }

// ParseRegistry validates and decodes a registry strictly, including the
// checks of [Registry.Validate].
func ParseRegistry(data []byte) (Registry, error) {
	r, err := parse[Registry](DefRegistry, data)
	if err != nil {
		return Registry{}, err
	}
	return r, r.unique()
}

// Validate checks the result against the schema.
func (r Result) Validate() error { return validate(DefResult, r) }

// Validate checks the directive against the schema.
func (d Directive) Validate() error { return validate(DefDirective, d) }

// Validate checks the segment against the schema.
func (s Segment) Validate() error { return validate(DefSegment, s) }

// Validate checks the registry against the schema, then that no two
// enabled commands claim the same name or alias and that no argument is
// declared twice.
func (r Registry) Validate() error {
	if err := validate(DefRegistry, r); err != nil {
		return err
	}
	return r.unique()
}

func (r Registry) unique() error {
	var errs []error
	seen := map[string]string{}
	for _, c := range r.Commands {
		if c.Args != nil {
			args := map[string]bool{}
			for _, a := range c.Args.Keys {
				if args[a.Name] {
					errs = append(errs, fmt.Errorf("directive registry: %s: argument %q declared twice", c.Name, a.Name))
				}
				args[a.Name] = true
			}
		}
		if c.Disabled {
			continue
		}
		for _, n := range append([]string{c.Name}, c.Aliases...) {
			if prev, ok := seen[n]; ok {
				errs = append(errs, fmt.Errorf("directive registry: %q is claimed by both %q and %q", n, prev, c.Name))
				continue
			}
			seen[n] = c.Name
		}
	}
	return errors.Join(errs...)
}
