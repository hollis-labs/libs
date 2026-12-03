package directives_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hollis-labs/libs/core/directives"
)

var update = flag.Bool("update", false, "rewrite the expected results of the test vectors")

// vector is one file in testdata/vectors (see testdata/vectors/README.md).
type vector struct {
	Description string          `json:"description"`
	Input       json.RawMessage `json:"input"`
	Options     json.RawMessage `json:"options,omitempty"`
	Expected    json.RawMessage `json:"expected,omitempty"`
}

type vectorOptions struct {
	Registry          *directives.Registry  `json:"registry,omitempty"`
	RegistryOverrides []directives.Registry `json:"registry_overrides,omitempty"`
	Accept            float64               `json:"accept,omitempty"`
	Review            float64               `json:"review,omitempty"`
	LineTags          *bool                 `json:"line_tags,omitempty"`
	AllowListItems    bool                  `json:"allow_list_items,omitempty"`
	AllowTables       bool                  `json:"allow_tables,omitempty"`
	MaxLineLength     int                   `json:"max_line_length,omitempty"`
}

func (o *vectorOptions) options() directives.Options {
	if o == nil {
		return directives.Options{}
	}
	opts := directives.Options{
		Accept:         o.Accept,
		Review:         o.Review,
		NoLineTags:     o.LineTags != nil && !*o.LineTags,
		AllowListItems: o.AllowListItems,
		AllowTables:    o.AllowTables,
		MaxLineLength:  o.MaxLineLength,
	}
	switch {
	case o.Registry != nil:
		opts.Registry = o.Registry
	case len(o.RegistryOverrides) > 0:
		r := directives.Merge(directives.DefaultRegistry(), o.RegistryOverrides...)
		opts.Registry = &r
	}
	return opts
}

func TestVectors(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "vectors", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 40 {
		t.Fatalf("found %d vectors, want at least 40", len(files))
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			var v vector
			d := json.NewDecoder(bytes.NewReader(raw))
			d.DisallowUnknownFields()
			if err := d.Decode(&v); err != nil {
				t.Fatalf("decode: %v", err)
			}
			var in directives.Input
			if err := strictDecode(v.Input, &in); err != nil {
				t.Fatalf("input: %v", err)
			}
			var o *vectorOptions
			if len(v.Options) > 0 {
				o = new(vectorOptions)
				if err := strictDecode(v.Options, o); err != nil {
					t.Fatalf("options: %v", err)
				}
			}
			got := directives.Parse(in, o.options())
			gotJSON := marshal(t, got)

			if *update {
				v.Expected = gotJSON
				out := marshal(t, v)
				var buf bytes.Buffer
				if err := json.Indent(&buf, out, "", "  "); err != nil {
					t.Fatal(err)
				}
				buf.WriteByte('\n')
				if err := os.WriteFile(f, buf.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			var want, have any
			if err := json.Unmarshal(v.Expected, &want); err != nil {
				t.Fatalf("expected: %v", err)
			}
			if err := json.Unmarshal(gotJSON, &have); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(want, have) {
				var w, h bytes.Buffer
				_ = json.Indent(&w, v.Expected, "", "  ")
				_ = json.Indent(&h, gotJSON, "", "  ")
				t.Fatalf("result differs\nwant:\n%s\ngot:\n%s", w.String(), h.String())
			}
		})
	}
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSpace(buf.Bytes())
}

func strictDecode(raw []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(out)
}
