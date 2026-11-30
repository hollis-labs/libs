package capture

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sort"
)

const schemaBaseURL = "https://schemas.hollis-labs.dev/fragments-engine/browser-capture-reader/v1/"

// SchemaName names one validation root of the v1 contract set.
type SchemaName string

const (
	SchemaCaptureEnvelope         SchemaName = "capture-envelope"
	SchemaCaptureResponse         SchemaName = "capture-response"
	SchemaCaptureCompletion       SchemaName = "capture-completion"
	SchemaCaptureStatus           SchemaName = "capture-status"
	SchemaPlayback                SchemaName = "playback"
	SchemaReadingState            SchemaName = "reading-state"
	SchemaReaderItem              SchemaName = "reader-item"
	SchemaReaderList              SchemaName = "reader-list"
	SchemaReaderCommand           SchemaName = "reader-command"
	SchemaReaderContext           SchemaName = "reader-context"
	SchemaReaderCollection        SchemaName = "reader-collection"
	SchemaReaderCollectionList    SchemaName = "reader-collection-list"
	SchemaReaderCollectionItems   SchemaName = "reader-collection-items"
	SchemaReaderCollectionCreate  SchemaName = "reader-collection-create"
	SchemaReaderCollectionUpdate  SchemaName = "reader-collection-update"
	SchemaReaderCollectionAddItem SchemaName = "reader-collection-add-item"
	SchemaReaderCollectionOrder   SchemaName = "reader-collection-order"
	SchemaReaderChanges           SchemaName = "reader-changes"
	SchemaConversationRef         SchemaName = "conversation-ref"
	SchemaAPIProblem              SchemaName = "error"
	SchemaCapabilities            SchemaName = "capabilities"
)

var schemaFiles = map[SchemaName]string{
	SchemaCaptureEnvelope:         "capture-envelope.schema.json",
	SchemaCaptureResponse:         "capture-response.schema.json",
	SchemaCaptureCompletion:       "capture-completion.schema.json",
	SchemaCaptureStatus:           "capture-status.schema.json",
	SchemaPlayback:                "playback.schema.json",
	SchemaReadingState:            "reading-state.schema.json",
	SchemaReaderItem:              "reader-item.schema.json",
	SchemaReaderList:              "reader-list.schema.json",
	SchemaReaderCommand:           "reader-command.schema.json",
	SchemaReaderContext:           "reader-context.schema.json",
	SchemaReaderCollection:        "reader-collection.schema.json",
	SchemaReaderCollectionList:    "reader-collection-list.schema.json",
	SchemaReaderCollectionItems:   "reader-collection-items.schema.json",
	SchemaReaderCollectionCreate:  "reader-collection-create.schema.json",
	SchemaReaderCollectionUpdate:  "reader-collection-update.schema.json",
	SchemaReaderCollectionAddItem: "reader-collection-add-item.schema.json",
	SchemaReaderCollectionOrder:   "reader-collection-order.schema.json",
	SchemaReaderChanges:           "reader-changes.schema.json",
	SchemaConversationRef:         "conversation-ref.schema.json",
	SchemaAPIProblem:              "error.schema.json",
	SchemaCapabilities:            "capabilities.schema.json",
}

//go:embed contract-manifest.json openapi.json schema/*.schema.json fixtures/*.json
var artifacts embed.FS

// Artifacts returns the exact OpenAPI, JSON Schema and fixture files of the
// v1 contract set, as embedded. Paths are "openapi.json",
// "contract-manifest.json", "schema/<name>.schema.json" and
// "fixtures/<name>.json".
func Artifacts() fs.FS {
	return artifacts
}

// OpenAPI returns the canonical OpenAPI 3.1 document.
func OpenAPI() ([]byte, error) {
	return artifacts.ReadFile("openapi.json")
}

// Schema returns the JSON Schema document of a validation root.
func Schema(name SchemaName) ([]byte, error) {
	filename, ok := schemaFiles[name]
	if !ok {
		return nil, fmt.Errorf("unknown contract schema %q", name)
	}
	return artifacts.ReadFile("schema/" + filename)
}

// SchemaID returns the stable absolute $id for a supported validation root.
func SchemaID(name SchemaName) (string, bool) {
	filename, ok := schemaFiles[name]
	if !ok {
		return "", false
	}
	return schemaBaseURL + filename, true
}

// SupportedSchemas lists the validation roots in deterministic order.
func SupportedSchemas() []SchemaName {
	names := make([]SchemaName, 0, len(schemaFiles))
	for name := range schemaFiles {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool { return names[i] < names[j] })
	return names
}

// DecodeError identifies the document type that failed to decode.
type DecodeError struct {
	Schema SchemaName
	Err    error
}

func (e *DecodeError) Error() string { return fmt.Sprintf("%s: %v", e.Schema, e.Err) }

func (e *DecodeError) Unwrap() error { return e.Err }

// DecodeCaptureEnvelope strictly decodes a capture manifest (see
// [decodeStrict] for what strict means).
func DecodeCaptureEnvelope(raw []byte) (CaptureEnvelope, error) {
	var v CaptureEnvelope
	if err := decodeStrict(SchemaCaptureEnvelope, raw, &v); err != nil {
		return CaptureEnvelope{}, err
	}
	if err := checkVersion(SchemaCaptureEnvelope, v.SchemaVersion, CaptureVersion); err != nil {
		return CaptureEnvelope{}, err
	}
	return v, nil
}

// DecodeCaptureCompletion strictly decodes a capture completion report.
func DecodeCaptureCompletion(raw []byte) (CaptureCompletionRequest, error) {
	var v CaptureCompletionRequest
	if err := decodeStrict(SchemaCaptureCompletion, raw, &v); err != nil {
		return CaptureCompletionRequest{}, err
	}
	if err := checkVersion(SchemaCaptureCompletion, v.SchemaVersion, CaptureCompletionVersion); err != nil {
		return CaptureCompletionRequest{}, err
	}
	return v, nil
}

// DecodeCaptureStatus strictly decodes a capture status document.
func DecodeCaptureStatus(raw []byte) (CaptureStatus, error) {
	var v CaptureStatus
	if err := decodeStrict(SchemaCaptureStatus, raw, &v); err != nil {
		return CaptureStatus{}, err
	}
	if err := checkVersion(SchemaCaptureStatus, v.SchemaVersion, CaptureStatusVersion); err != nil {
		return CaptureStatus{}, err
	}
	return v, nil
}

// DecodeCaptureManifestResponse strictly decodes a capture manifest response.
// Its reader_item stays raw JSON and is not checked.
func DecodeCaptureManifestResponse(raw []byte) (CaptureManifestResponse, error) {
	var v CaptureManifestResponse
	if err := decodeStrict(SchemaCaptureResponse, raw, &v); err != nil {
		return CaptureManifestResponse{}, err
	}
	if err := checkVersion(SchemaCaptureResponse, v.SchemaVersion, CaptureResultVersion); err != nil {
		return CaptureManifestResponse{}, err
	}
	return v, nil
}

// DecodeAPIProblem strictly decodes an API problem document.
func DecodeAPIProblem(raw []byte) (APIProblem, error) {
	var v APIProblem
	if err := decodeStrict(SchemaAPIProblem, raw, &v); err != nil {
		return APIProblem{}, err
	}
	return v, nil
}

// DecodeCapabilities strictly decodes a capability discovery document. Its
// reader block stays raw JSON and is not checked.
func DecodeCapabilities(raw []byte) (CapabilityDiscovery, error) {
	var v CapabilityDiscovery
	if err := decodeStrict(SchemaCapabilities, raw, &v); err != nil {
		return CapabilityDiscovery{}, err
	}
	if err := checkVersion(SchemaCapabilities, v.SchemaVersion, CapabilitiesVersion); err != nil {
		return CapabilityDiscovery{}, err
	}
	return v, nil
}

// decodeStrict binds one complete JSON document to dst. It rejects malformed
// JSON, fields the Go type does not declare (the v1 schemas are closed), and
// trailing values. It does not evaluate the JSON Schemas: enums, patterns,
// discriminator combinations and required fields are not checked here.
// Full schema validation is the job of a JSON Schema 2020-12 validator in the
// consuming application, fed from [Artifacts]; this package stays
// standard-library only.
func decodeStrict(name SchemaName, raw []byte, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return &DecodeError{Schema: name, Err: err}
	}
	var extra json.RawMessage
	switch err := decoder.Decode(&extra); {
	case errors.Is(err, io.EOF):
		return nil
	case err == nil:
		return &DecodeError{Schema: name, Err: errors.New("multiple JSON values are not allowed")}
	default:
		return &DecodeError{Schema: name, Err: err}
	}
}

func checkVersion(name SchemaName, got, want string) error {
	if got != want {
		return &DecodeError{Schema: name, Err: fmt.Errorf("schema_version %q, want %q", got, want)}
	}
	return nil
}
