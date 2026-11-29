package pipeline

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
)

// Canonical encodes JSON with lexicographically sorted object keys, compact
// separators and HTML escaping disabled. Arrays retain order. Numbers retain
// their JSON representation (integer revisions never round through float64).
// This is the pipeline canonical format, not an implementation of RFC 8785.
func Canonical(value any) ([]byte, error) {
	b, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("pipeline canonical: %w", err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if err = d.Decode(&v); err != nil {
		return nil, fmt.Errorf("pipeline canonical: %w", err)
	}
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	if err = e.Encode(v); err != nil {
		return nil, fmt.Errorf("pipeline canonical: %w", err)
	}
	return bytes.TrimSuffix(out.Bytes(), []byte{'\n'}), nil
}

// Digest returns a prefixed SHA-256 digest. PolicyBundle excludes only its
// top-level digest and created_at. ContextSnapshot excludes id. Candidate
// hashes only base and ops (the immutable replay input). ReplayReport excludes
// digest, all identifier fields (id and *_id) and timestamp fields recursively;
// its unordered report collections are sorted first. Other values hash whole.
func Digest(value any) (string, error) {
	rv := reflect.ValueOf(value)
	for rv.IsValid() && rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return "", fmt.Errorf("pipeline digest: nil value")
		}
		rv = rv.Elem()
	}
	if rv.IsValid() {
		value = rv.Interface()
	}
	if c, ok := value.(Candidate); ok {
		value = struct {
			Base Base      `json:"base"`
			Ops  []PatchOp `json:"ops"`
		}{c.Base, c.Ops}
	}
	if r, ok := value.(ReplayReport); ok {
		r.Window.NotReplayable = slices.Clone(r.Window.NotReplayable)
		slices.SortFunc(r.Window.NotReplayable, func(a, b ReplayOmission) int {
			if n := strings.Compare(a.Reason, b.Reason); n != 0 {
				return n
			}
			return cmp.Compare(a.Count, b.Count)
		})
		r.Outcomes.Transitions = slices.Clone(r.Outcomes.Transitions)
		slices.SortFunc(r.Outcomes.Transitions, func(a, b Transition) int {
			if n := strings.Compare(a.From, b.From); n != 0 {
				return n
			}
			if n := strings.Compare(a.To, b.To); n != 0 {
				return n
			}
			return cmp.Compare(a.Count, b.Count)
		})
		r.Sample = slices.Clone(r.Sample)
		slices.SortFunc(r.Sample, func(a, b ReplaySample) int {
			if n := strings.Compare(a.Before, b.Before); n != 0 {
				return n
			}
			if n := strings.Compare(a.After, b.After); n != 0 {
				return n
			}
			return strings.Compare(a.Feedback, b.Feedback)
		})
		value = r
	}
	b, err := Canonical(value)
	if err != nil {
		return "", err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if err = d.Decode(&v); err != nil {
		return "", err
	}
	if m, ok := v.(map[string]any); ok {
		switch value.(type) {
		case PolicyBundle:
			delete(m, "digest")
			delete(m, "created_at")
		case ContextSnapshot:
			delete(m, "id")
		case ReplayReport:
			delete(m, "digest")
			stripReportMetadata(m)
		}
	}
	b, err = Canonical(v)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(h[:]), nil
}
func stripReportMetadata(v any) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if k == "id" || strings.HasSuffix(k, "_id") || k == "at" || strings.HasSuffix(k, "_at") {
				delete(x, k)
			} else {
				stripReportMetadata(val)
			}
		}
	case []any:
		for _, val := range x {
			stripReportMetadata(val)
		}
	}
}

// SnapshotID hashes all resolved snapshot fields except ID itself.
func SnapshotID(s ContextSnapshot) (string, error) {
	d, err := Digest(s)
	if err != nil {
		return "", err
	}
	return "ctx_" + strings.TrimPrefix(d, "sha256:")[:16], nil
}

// DecisionID implements the contract's literal pipe-delimited subject key.
// Identifiers supplied by a host must not contain '|'; Validate checks this.
// A recovered turn without a run ID uses the empty runID string.
func DecisionID(seat, session, conversationID, runID string, subject Subject) string {
	h := sha256.Sum256([]byte(strings.Join([]string{seat, session, conversationID, runID, subject.Kind, subject.Key}, "|")))
	return "dec_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(h[:]))[:26]
}

// CandidateDigest binds a replay to its base and ordered patch operations.
func CandidateDigest(base Base, ops []PatchOp) (string, error) {
	return Digest(Candidate{Base: base, Ops: ops})
}

// Decode strictly decodes one complete JSON document. Unknown, duplicate,
// incorrectly cased and missing required fields are rejected at every depth.
// Call the type's Validate method as well for semantic invariants.
func Decode(data []byte, dst any) error {
	t := reflect.TypeOf(dst)
	if t == nil || t.Kind() != reflect.Pointer || reflect.ValueOf(dst).IsNil() {
		return invalid("decode destination must be a non-nil pointer")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := uniqueJSON(d); err != nil {
		return invalid("invalid JSON: %v", err)
	}
	if _, err := d.Token(); err != io.EOF {
		return invalid("expected one JSON document")
	}
	if err := checkShape(data, t.Elem(), "$"); err != nil {
		return err
	}
	d = json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return invalid("decode: %v", err)
	}
	return nil
}
func uniqueJSON(d *json.Decoder) error {
	tok, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return err
			}
			key, ok := k.(string)
			if !ok {
				return fmt.Errorf("object key is not a string")
			}
			if seen[key] {
				return fmt.Errorf("duplicate field %q", key)
			}
			seen[key] = true
			if err = uniqueJSON(d); err != nil {
				return err
			}
		}
	case '[':
		for d.More() {
			if err = uniqueJSON(d); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unexpected delimiter %q", delim)
	}
	_, err = d.Token()
	return err
}
func checkShape(data []byte, t reflect.Type, path string) error {
	null := bytes.Equal(bytes.TrimSpace(data), []byte("null"))
	if t.Kind() == reflect.Pointer {
		if null {
			return nil
		}
		return checkShape(data, t.Elem(), path)
	}
	if t == reflect.TypeFor[json.RawMessage]() || t.Kind() == reflect.Interface {
		return nil
	}
	if null {
		if t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
			return nil
		}
		return invalid("%s must not be null", path)
	}
	if t.Kind() == reflect.Struct && t.PkgPath() != "time" {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(data, &obj); err != nil {
			return invalid("%s must be an object", path)
		}
		fields := map[string]reflect.StructField{}
		var collect func(reflect.Type)
		collect = func(st reflect.Type) {
			for i := 0; i < st.NumField(); i++ {
				f := st.Field(i)
				if !f.IsExported() {
					continue
				}
				if f.Anonymous {
					collect(f.Type)
					continue
				}
				n := strings.Split(f.Tag.Get("json"), ",")[0]
				if n == "-" {
					continue
				}
				if n == "" {
					n = f.Name
				}
				fields[n] = f
			}
		}
		collect(t)
		for name := range obj {
			if _, ok := fields[name]; !ok {
				return invalid("%s: unknown field %q", path, name)
			}
		}
		for name, f := range fields {
			b, ok := obj[name]
			parts := strings.Split(f.Tag.Get("json"), ",")
			if !ok {
				if !slices.Contains(parts, "omitempty") && !slices.Contains(parts, "omitzero") {
					return invalid("%s: missing field %q", path, name)
				}
				continue
			}
			if err := checkShape(b, f.Type, path+"."+name); err != nil {
				return err
			}
			if values := f.Tag.Get("enum"); values != "" {
				var v string
				if err := json.Unmarshal(b, &v); err != nil || !slices.Contains(strings.Split(values, ","), v) {
					return invalid("%s.%s: unsupported value", path, name)
				}
			}
		}
		return nil
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		var a []json.RawMessage
		if err := json.Unmarshal(data, &a); err != nil {
			return invalid("%s must be an array", path)
		}
		for i, b := range a {
			if err := checkShape(b, t.Elem(), fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case reflect.Map:
		var m map[string]json.RawMessage
		if err := json.Unmarshal(data, &m); err != nil {
			return invalid("%s must be an object", path)
		}
		for k, b := range m {
			if err := checkShape(b, t.Elem(), path+"."+k); err != nil {
				return err
			}
		}
	default:
		v := reflect.New(t)
		if err := json.Unmarshal(data, v.Interface()); err != nil {
			return invalid("%s: %v", path, err)
		}
	}
	return nil
}
