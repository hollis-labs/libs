package delivery

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"text/template"
)

// TemplateData is what a config template sees. Payload values reach a
// template as data, substituted by value: a body or metadata value that
// contains "{{...}}" renders as that literal text and never executes. Only the
// template string itself, which comes from destination config, is parsed.
type TemplateData struct {
	Destination Destination
	Subject     Subject
	MediaType   string
	// Body is the payload body as a string.
	Body string
	// Metadata is the payload metadata; a missing key renders as "".
	Metadata map[string]string
}

// NewTemplateData builds the template view of a payload for a destination.
func NewTemplateData(destination Destination, payload Payload) TemplateData {
	meta := payload.Metadata
	if meta == nil {
		meta = map[string]string{}
	}
	return TemplateData{
		Destination: destination,
		Subject:     payload.Subject,
		MediaType:   payload.MediaType,
		Body:        string(payload.Body),
		Metadata:    meta,
	}
}

func templateFuncs() template.FuncMap {
	return template.FuncMap{
		// truncate is pipe-friendly: {{.Metadata.title | truncate 160}}
		"truncate": func(n int, s string) string { return TruncateRunes(s, n) },
		// json encodes a value as compact JSON: {{json .Metadata}}
		"json": func(v any) (string, error) {
			raw, err := json.Marshal(v)
			if err != nil {
				return "", err
			}
			return string(raw), nil
		},
	}
}

// RenderTemplate renders a config value against data. Every string leaf is
// executed as a text/template; maps and slices are walked; other values
// (numbers, bools, nil) pass through unchanged.
func RenderTemplate(tmpl any, data TemplateData) (any, error) {
	switch v := tmpl.(type) {
	case string:
		return renderTemplateString(v, data)
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, value := range v {
			rendered, err := RenderTemplate(value, data)
			if err != nil {
				return nil, fmt.Errorf("field %q: %w", key, err)
			}
			out[key] = rendered
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, value := range v {
			rendered, err := RenderTemplate(value, data)
			if err != nil {
				return nil, fmt.Errorf("index %d: %w", i, err)
			}
			out[i] = rendered
		}
		return out, nil
	default:
		return v, nil
	}
}

func renderTemplateString(raw string, data TemplateData) (string, error) {
	if !strings.Contains(raw, "{{") {
		// The common case is a plain string with no template markup at all;
		// skip the parse for it.
		return raw, nil
	}
	tmpl, err := template.New("argument").Option("missingkey=zero").Funcs(templateFuncs()).Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse template %q: %w", raw, err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute template %q: %w", raw, err)
	}
	return buf.String(), nil
}

// TruncateRunes cuts s to at most n runes.
func TruncateRunes(s string, n int) string {
	runes := []rune(s)
	if n < 0 || len(runes) <= n {
		return s
	}
	return string(runes[:n])
}
