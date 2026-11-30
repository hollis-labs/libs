package capture

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"sort"
	"strings"
	"testing"
)

func TestArtifactsAreByteIdenticalToSource(t *testing.T) {
	seen := map[string]bool{}
	err := fs.WalkDir(artifacts, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := artifacts.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		want, ok := sourceSHA256[path]
		if !ok {
			t.Errorf("embedded artifact %s is not in the source list", path)
		} else if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s sha256 = %s, want %s (source bytes changed)", path, got, want)
		}
		seen[path] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for path := range sourceSHA256 {
		if !seen[path] {
			t.Errorf("source artifact %s is not embedded", path)
		}
	}
}

// Adapted from FE TestCanonicalSchemasCompile: without a validator, check that
// every root parses and carries the published $id.
func TestCanonicalSchemasCarryPublishedIDs(t *testing.T) {
	for _, name := range SupportedSchemas() {
		raw, err := Schema(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var doc struct {
			ID     string `json:"$id"`
			Schema string `json:"$schema"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		id, ok := SchemaID(name)
		if !ok || doc.ID != id {
			t.Errorf("%s: $id %q, SchemaID %q", name, doc.ID, id)
		}
		if doc.Schema != "https://json-schema.org/draft/2020-12/schema" {
			t.Errorf("%s: $schema %q", name, doc.Schema)
		}
	}
	if _, err := Schema("nope"); err == nil {
		t.Fatal("unknown schema accepted")
	}
	if len(SupportedSchemas()) != 21 {
		t.Fatalf("roots = %d, want 21", len(SupportedSchemas()))
	}
}

func TestValidCaptureFixturesDecodeStrictly(t *testing.T) {
	tests := []struct {
		file   string
		decode func([]byte) error
	}{
		{"valid-capture-youtube.json", func(b []byte) error { _, err := DecodeCaptureEnvelope(b); return err }},
		{"valid-capture-service.json", func(b []byte) error { _, err := DecodeCaptureEnvelope(b); return err }},
		{"valid-capture-completion.json", func(b []byte) error { _, err := DecodeCaptureCompletion(b); return err }},
		{"valid-capture-service-response.json", func(b []byte) error { _, err := DecodeCaptureManifestResponse(b); return err }},
		{"valid-api-problem.json", func(b []byte) error { _, err := DecodeAPIProblem(b); return err }},
		{"valid-capabilities.json", func(b []byte) error { _, err := DecodeCapabilities(b); return err }},
	}
	for _, test := range tests {
		t.Run(test.file, func(t *testing.T) {
			if err := test.decode(readFixture(t, test.file)); err != nil {
				t.Fatalf("valid fixture rejected: %v", err)
			}
		})
	}
}

// Ported from FE TestTypedEdgeDecodersValidateBeforeBinding (capture part).
func TestTypedEdgeDecodersBind(t *testing.T) {
	envelope, err := DecodeCaptureEnvelope(readFixture(t, "valid-capture-youtube.json"))
	if err != nil {
		t.Fatalf("decode valid capture: %v", err)
	}
	if envelope.SchemaVersion != CaptureVersion || envelope.Source.ProviderItemID != "3RmtNXqnreI" || envelope.Source.SourceItemKey != "youtube:3RmtNXqnreI" {
		t.Fatalf("unexpected capture binding: %#v", envelope)
	}
	completion, err := DecodeCaptureCompletion(readFixture(t, "valid-capture-completion.json"))
	if err != nil || completion.SchemaVersion != CaptureCompletionVersion || len(completion.Assets) == 0 {
		t.Fatalf("unexpected completion binding: %#v, %v", completion, err)
	}
	problem, err := DecodeAPIProblem(readFixture(t, "valid-api-problem.json"))
	if err != nil || problem.Code != "validation_failed" || len(problem.Errors) != 1 || problem.Errors[0].Pointer != "/media/0/variants/0/kind" {
		t.Fatalf("unexpected problem binding: %#v, %v", problem, err)
	}
}

// Adapted from FE TestResponseAndListSchemasComposeReaderItem: the response
// carries its Reader item as raw JSON, round-tripped unchanged.
func TestManifestResponseKeepsReaderItemRaw(t *testing.T) {
	resp, err := DecodeCaptureManifestResponse(readFixture(t, "valid-capture-service-response.json"))
	if err != nil {
		t.Fatal(err)
	}
	var reader map[string]any
	if err := json.Unmarshal(resp.ReaderItem, &reader); err != nil || reader["schema_version"] != "fe.reader.item.v1" {
		t.Fatalf("reader_item not kept as raw JSON: %v %v", reader["schema_version"], err)
	}
	again, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeCaptureManifestResponse(again); err != nil {
		t.Fatalf("re-encoded response does not decode: %v", err)
	}
	caps, err := DecodeCapabilities(readFixture(t, "valid-capabilities.json"))
	if err != nil || len(caps.Reader) == 0 {
		t.Fatalf("capabilities reader block not kept: %v", err)
	}
}

func TestStrictDecodingRejects(t *testing.T) {
	valid := readFixture(t, "valid-capture-youtube.json")
	var doc map[string]any
	if err := json.Unmarshal(valid, &doc); err != nil {
		t.Fatal(err)
	}
	mutate := func(f func(map[string]any)) []byte {
		var copyDoc map[string]any
		_ = json.Unmarshal(valid, &copyDoc)
		f(copyDoc)
		raw, _ := json.Marshal(copyDoc)
		return raw
	}
	cases := map[string][]byte{
		"unknown top-level field": mutate(func(m map[string]any) { m["inbox_disposition"] = "keep" }),
		"unknown nested field":    mutate(func(m map[string]any) { m["source"].(map[string]any)["raw_html"] = "<iframe>" }),
		"wrong schema_version":    mutate(func(m map[string]any) { m["schema_version"] = "fe.capture.v2" }),
		"trailing value":          append(append([]byte{}, valid...), []byte(" {}")...),
		"malformed":               []byte(`{"schema_version":`),
		"wrong type":              mutate(func(m map[string]any) { m["tags"] = "not-a-list" }),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := DecodeCaptureEnvelope(raw)
			var de *DecodeError
			if !errors.As(err, &de) || de.Schema != SchemaCaptureEnvelope {
				t.Fatalf("err = %v, want *DecodeError for capture-envelope", err)
			}
		})
	}
	if _, err := DecodeCaptureCompletion(readFixture(t, "valid-capture-youtube.json")); err == nil {
		t.Fatal("a capture envelope decoded as a completion report")
	}
}

// Fixtures whose rejection needs JSON Schema evaluation (patterns, enums,
// required fields, discriminator combinations) or that belong to Reader
// documents with no Go type here. Their rejection tests stay with the
// application that runs a JSON Schema validator (content-pipeline, A3).
var deferredInvalidFixtures = map[string]string{
	"invalid-capture-unnamespaced-extension.json":    "capture-envelope: extension key pattern provider.<name>",
	"invalid-capture-media-discriminator.json":       "capture-envelope: variant kind / mime discriminator",
	"invalid-browser-capture-missing-urls.json":      "capture-envelope: required submitted/canonical URLs",
	"invalid-api-problem-missing-errors.json":        "error: errors required for validation_failed",
	"invalid-reader-command-patch.json":              "reader-command (Reader)",
	"invalid-playback-html.json":                     "playback (Reader)",
	"invalid-reading-position-discriminator.json":    "reading-state (Reader)",
	"invalid-reader-context-messages.json":           "reader-context (Reader)",
	"invalid-reader-collection-order-duplicate.json": "reader-collection-order (Reader)",
	"invalid-reader-collection-update-empty.json":    "reader-collection-update (Reader)",
	"invalid-reader-changes-missing-cursor.json":     "reader-changes (Reader)",
}

// Valid Reader fixtures: carried as wire artifacts, checked as JSON only.
var readerValidFixtures = []string{
	"valid-reader-video.json", "valid-reader-non-web.json", "valid-reader-command.json",
	"valid-reader-context.json", "valid-conversation-ref.json", "valid-reader-collection.json",
	"valid-reader-collection-list.json", "valid-reader-collection-order.json", "valid-reader-changes.json",
}

func TestEveryFixtureIsAccountedFor(t *testing.T) {
	covered := map[string]bool{
		"valid-capture-youtube.json": true, "valid-capture-service.json": true, "valid-capture-completion.json": true,
		"valid-capture-service-response.json": true, "valid-api-problem.json": true, "valid-capabilities.json": true,
	}
	for _, f := range readerValidFixtures {
		covered[f] = true
	}
	for f := range deferredInvalidFixtures {
		covered[f] = true
	}
	entries, err := fs.ReadDir(artifacts, "fixtures")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
		raw := readFixture(t, e.Name())
		if !json.Valid(raw) {
			t.Errorf("%s is not valid JSON", e.Name())
		}
		if !covered[e.Name()] {
			t.Errorf("fixture %s is not covered by a test or the deferred list", e.Name())
		}
	}
	sort.Strings(names)
	if len(names) != len(covered) {
		t.Errorf("fixtures = %d, accounted = %d", len(names), len(covered))
	}
}

// Ported from FE TestContractManifestReferencesEmbeddedArtifacts.
func TestContractManifestReferencesEmbeddedArtifacts(t *testing.T) {
	raw, err := artifacts.ReadFile("contract-manifest.json")
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var manifest struct {
		OpenAPI string            `json:"openapi"`
		Schemas map[string]string `json:"schemas"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	paths := []string{manifest.OpenAPI}
	for _, filename := range manifest.Schemas {
		paths = append(paths, filename)
	}
	for _, filename := range paths {
		if _, err := fs.Stat(artifacts, filename); err != nil {
			t.Errorf("manifest artifact %q is missing: %v", filename, err)
		}
	}
}

// Ported from FE TestOpenAPI31ReferencesPublishedSchemas.
func TestOpenAPI31ReferencesPublishedSchemas(t *testing.T) {
	raw, err := OpenAPI()
	if err != nil {
		t.Fatalf("read OpenAPI: %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatalf("parse OpenAPI: %v", err)
	}
	if got := document["openapi"]; got != "3.1.0" {
		t.Fatalf("openapi = %v, want 3.1.0", got)
	}
	if got := document["jsonSchemaDialect"]; got != "https://json-schema.org/draft/2020-12/schema" {
		t.Fatalf("jsonSchemaDialect = %v", got)
	}
	refs := collectRefs(document)
	if len(refs) == 0 {
		t.Fatal("OpenAPI document has no schema references")
	}
	for _, ref := range refs {
		if !strings.HasPrefix(ref, "./") {
			continue
		}
		filename := strings.TrimPrefix(strings.SplitN(ref, "#", 2)[0], "./")
		if _, err := fs.Stat(artifacts, filename); err != nil {
			t.Errorf("unresolved OpenAPI reference %q: %v", ref, err)
		}
	}
	paths, ok := document["paths"].(map[string]any)
	if !ok {
		t.Fatal("OpenAPI paths are missing")
	}
	for _, required := range []string{
		"/v1/capabilities",
		"/v1/captures",
		"/v1/captures/{captureId}",
		"/v1/captures/{captureId}/assets/{clientVariantId}/content",
		"/v1/captures/{captureId}/complete",
		"/v1/reader/items",
		"/v1/reader/items/{fragmentId}",
		"/v1/reader/items/{fragmentId}/commands",
		"/v1/reader/items/{fragmentId}/context",
		"/v1/reader/items/{fragmentId}/conversations",
		"/v1/reader/changes",
		"/v1/reader/collections",
		"/v1/reader/collections/{collectionId}",
		"/v1/reader/collections/{collectionId}/items",
		"/v1/reader/collections/{collectionId}/items/{fragmentId}",
		"/v1/reader/collections/{collectionId}/order",
	} {
		if _, exists := paths[required]; !exists {
			t.Errorf("OpenAPI path %q is missing", required)
		}
	}
	completionPath := paths["/v1/captures/{captureId}/complete"].(map[string]any)
	completionPost := completionPath["post"].(map[string]any)
	completionResponses := completionPost["responses"].(map[string]any)
	if _, exists := completionResponses["413"]; !exists {
		t.Fatal("capture completion does not declare its payload-too-large Problem response")
	}
	assertRawBinaryAssetBodies(t, paths)
}

func assertRawBinaryAssetBodies(t *testing.T, paths map[string]any) {
	t.Helper()
	uploadPath := paths["/v1/captures/{captureId}/assets/{clientVariantId}/content"].(map[string]any)
	put := uploadPath["put"].(map[string]any)
	requestBody := put["requestBody"].(map[string]any)
	content := requestBody["content"].(map[string]any)
	if len(content) == 0 {
		t.Fatal("asset upload has no media types")
	}
	for mediaType, rawMedia := range content {
		media := rawMedia.(map[string]any)
		schema := media["schema"].(map[string]any)
		if got := schema["type"]; got != "string" {
			t.Errorf("%s upload type = %v, want string", mediaType, got)
		}
		if got := schema["format"]; got != "binary" {
			t.Errorf("%s upload format = %v, want binary", mediaType, got)
		}
		if _, encoded := schema["contentEncoding"]; encoded {
			t.Errorf("%s upload incorrectly describes base64-encoded text", mediaType)
		}
	}
}

func readFixture(t *testing.T, filename string) []byte {
	t.Helper()
	raw, err := artifacts.ReadFile("fixtures/" + filename)
	if err != nil {
		t.Fatalf("read fixture %s: %v", filename, err)
	}
	return raw
}

func collectRefs(value any) []string {
	var refs []string
	var walk func(any)
	walk = func(value any) {
		switch typed := value.(type) {
		case map[string]any:
			for key, child := range typed {
				if key == "$ref" {
					if ref, ok := child.(string); ok {
						refs = append(refs, ref)
					}
					continue
				}
				walk(child)
			}
		case []any:
			for _, child := range typed {
				walk(child)
			}
		}
	}
	walk(value)
	return refs
}
