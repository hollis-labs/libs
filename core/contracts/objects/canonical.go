package objects

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/cyberphone/json-canonicalization/go/src/webpki.org/jsoncanonicalizer"
)

// canonicalJSON returns the RFC 8785 (JCS) form of a JSON object or array.
// It rejects invalid JSON and duplicate object keys, and admits only numbers
// in the finite binary64 domain whose integer values are exactly
// representable, so a large identifier is never silently rounded and a
// nonzero value never underflows to zero.
func canonicalJSON(data []byte) ([]byte, error) {
	if !json.Valid(data) {
		return nil, errors.New("invalid JSON")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		n, ok := token.(json.Number)
		if !ok {
			continue
		}
		f, err := strconv.ParseFloat(string(n), 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return nil, errors.New("number outside finite binary64 domain")
		}
		if math.Trunc(f) == f && math.Abs(f) > 9007199254740991 {
			return nil, errors.New("integer outside safe binary64 range; encode exact large values as strings")
		}
		significand := strings.Split(strings.ToLower(string(n)), "e")[0]
		if f == 0 && strings.ContainsAny(significand, "123456789") {
			return nil, errors.New("number underflows binary64; encode exact small values as strings")
		}
	}
	out, err := jsoncanonicalizer.Transform(data)
	if err != nil {
		return nil, fmt.Errorf("invalid canonical JSON: %w", err)
	}
	return out, nil
}

// decodeStrict decodes exactly one JSON value into out and rejects unknown
// fields.
func decodeStrict(data []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("unexpected data after JSON value")
	}
	return nil
}
