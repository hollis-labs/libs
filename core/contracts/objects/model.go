package objects

import (
	"encoding/json"
	"fmt"
)

// Kind ties a Go type to its kind definition. T is the type of the object's
// data. It is safe for concurrent use.
type Kind[T any] struct {
	c *Compiled
}

// NewKind compiles def for the Go type T.
func NewKind[T any](def KindDef) (*Kind[T], error) {
	c, err := Compile(def)
	if err != nil {
		return nil, err
	}
	return &Kind[T]{c: c}, nil
}

// MustKind is [NewKind] for package-level variables; it panics on an
// invalid definition.
func MustKind[T any](def KindDef) *Kind[T] {
	k, err := NewKind[T](def)
	if err != nil {
		panic(err)
	}
	return k
}

// Compiled returns the compiled definition.
func (k *Kind[T]) Compiled() *Compiled { return k.c }

// Def returns a copy of the definition.
func (k *Kind[T]) Def() KindDef { return k.c.Def() }

// Ref returns the kind's name and version.
func (k *Kind[T]) Ref() KindRef { return k.c.Ref() }

// Hash returns the definition hash.
func (k *Kind[T]) Hash() string { return k.c.Hash() }

// Parse validates JSON data against the kind's schema and decodes it into
// T, rejecting fields T does not declare.
func (k *Kind[T]) Parse(data []byte) (T, error) {
	var v T
	if err := k.c.ValidateData(data); err != nil {
		return v, err
	}
	if err := decodeStrict(data, &v); err != nil {
		return v, fmt.Errorf("%s data: %w", k.Ref(), err)
	}
	return v, nil
}

// Marshal encodes v and validates the result against the kind's schema.
func (k *Kind[T]) Marshal(v T) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("%s data: %w", k.Ref(), err)
	}
	if err := k.c.ValidateData(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// Validate checks v against the kind's schema.
func (k *Kind[T]) Validate(v T) error {
	_, err := k.Marshal(v)
	return err
}

// Encode returns o with its kind, version, definition hash and data set
// from v. It validates the data, not the rest of the envelope.
func (k *Kind[T]) Encode(o Object, v T) (Object, error) {
	raw, err := k.Marshal(v)
	if err != nil {
		return Object{}, err
	}
	o.Kind, o.KindVersion, o.SchemaHash, o.Data = k.c.def.Name, k.c.def.Version, k.c.hash, raw
	return o, nil
}

// Decode validates o against the kind ([Compiled.ValidateObject]) and
// decodes its data into T.
func (k *Kind[T]) Decode(o Object) (T, error) {
	var v T
	if err := k.c.ValidateObject(o); err != nil {
		return v, err
	}
	if err := decodeStrict(o.Data, &v); err != nil {
		return v, fmt.Errorf("%s data: %w", k.Ref(), err)
	}
	return v, nil
}
