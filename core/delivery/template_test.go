package delivery

import "testing"

func data() TemplateData { return NewTemplateData(Destination{Name: "d", Kind: "api"}, testPayload()) }

func TestRenderTemplate_ScalarsPassThroughUnchanged(t *testing.T) {
	rendered, err := RenderTemplate(map[string]any{"kind": "attention", "count": 3, "enabled": true}, data())
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	m := rendered.(map[string]any)
	if m["kind"] != "attention" || m["count"] != 3 || m["enabled"] != true {
		t.Fatalf("expected non-template values passed through unchanged, got %#v", m)
	}
}

func TestRenderTemplate_InterpolatesPayloadFieldsAndFuncs(t *testing.T) {
	rendered, err := RenderTemplate(map[string]any{
		"idempotency_key": "app:{{.Subject.ID}}",
		"title":           "{{.Metadata.title | truncate 5}}",
		"source":          map[string]any{"application_id": "pipeline", "agent_id": "{{.Metadata.source}}"},
		"tags":            []any{"static", "{{.Metadata.source_type}}"},
		"missing":         "[{{.Metadata.nope}}]",
		"dest":            "{{.Destination.Name}}:{{.MediaType}}",
	}, data())
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	m := rendered.(map[string]any)
	if m["idempotency_key"] != "app:item-123" {
		t.Fatalf("unexpected idempotency_key: %#v", m["idempotency_key"])
	}
	if m["title"] != "Sessi" {
		t.Fatalf("expected truncated title, got %#v", m["title"])
	}
	if m["source"].(map[string]any)["agent_id"] != "chat" {
		t.Fatalf("expected nested map field rendered, got %#v", m["source"])
	}
	if m["tags"].([]any)[1] != "session" {
		t.Fatalf("expected slice element rendered, got %#v", m["tags"])
	}
	if m["missing"] != "[]" {
		t.Fatalf("expected missing metadata key to render empty, got %#v", m["missing"])
	}
	if m["dest"] != "d:text/markdown" {
		t.Fatalf("unexpected dest: %#v", m["dest"])
	}
}

// Only the config string is parsed; payload text that looks like template
// syntax is substituted literally.
func TestRenderTemplate_PayloadIsDataNeverTemplateSyntax(t *testing.T) {
	p := testPayload()
	p.Body = []byte(`Please review {{.Subject.ID}} and {{json .Metadata}} literally.`)
	p.Metadata["title"] = "{{.Body}}"
	rendered, err := RenderTemplate(map[string]any{"details": "{{.Body}}", "title": "{{.Metadata.title}}"}, NewTemplateData(Destination{}, p))
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	m := rendered.(map[string]any)
	if m["details"] != string(p.Body) || m["title"] != "{{.Body}}" {
		t.Fatalf("expected payload substituted verbatim as data, got %#v", m)
	}
}

func TestRenderTemplate_PlainStringsSkipParsing(t *testing.T) {
	rendered, err := RenderTemplate("no braces here", TemplateData{})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if rendered != "no braces here" {
		t.Fatalf("expected plain string unchanged, got %#v", rendered)
	}
}

func TestRenderTemplate_InvalidTemplateErrors(t *testing.T) {
	if _, err := RenderTemplate(map[string]any{"bad": "{{.Subject.Nope("}, data()); err == nil {
		t.Fatal("expected an error for malformed template syntax")
	}
}

func TestTruncateRunes(t *testing.T) {
	if got := TruncateRunes("héllo", 2); got != "hé" {
		t.Fatalf("got %q", got)
	}
	if got := TruncateRunes("abc", 10); got != "abc" {
		t.Fatalf("got %q", got)
	}
}
