package capture

import (
	"encoding/json"
	"time"
)

// Wire versions of the capture-side documents. The Reader documents of the
// same v1 contract set are carried as schema files only.
const (
	CaptureVersion           = "fe.capture.v1"
	CaptureResultVersion     = "fe.capture.result.v1"
	CaptureCompletionVersion = "fe.capture.completion.v1"
	CaptureStatusVersion     = "fe.capture.status.v1"
	CapabilitiesVersion      = "fe.capabilities.v1"
)

type ProviderExtensions map[string]map[string]any

type ClientInfo struct {
	Kind    string `json:"kind"`
	Version string `json:"version"`
}

type Canonicalizer struct {
	Adapter string `json:"adapter"`
	Version string `json:"version"`
}

type SourceIdentity struct {
	SourceRegistrationID string         `json:"source_registration_id,omitempty"`
	SubmittedURL         string         `json:"submitted_url,omitempty"`
	CanonicalURL         string         `json:"canonical_url,omitempty"`
	Provider             string         `json:"provider"`
	ProviderItemID       string         `json:"provider_item_id,omitempty"`
	SourceItemKey        string         `json:"source_item_key"`
	SourceLocator        string         `json:"source_locator,omitempty"`
	SegmentKey           string         `json:"segment_key"`
	Canonicalizer        *Canonicalizer `json:"canonicalizer,omitempty"`
}

type DocumentContent struct {
	Format string `json:"format"`
	Body   string `json:"body"`
}

type DocumentObservation struct {
	Title       string             `json:"title,omitempty"`
	Description string             `json:"description,omitempty"`
	Byline      string             `json:"byline,omitempty"`
	PublishedAt *time.Time         `json:"published_at,omitempty"`
	Language    string             `json:"language,omitempty"`
	Content     *DocumentContent   `json:"content,omitempty"`
	Extensions  ProviderExtensions `json:"extensions,omitempty"`
}

type TextQuoteSelector struct {
	Exact  string `json:"exact"`
	Prefix string `json:"prefix,omitempty"`
	Suffix string `json:"suffix,omitempty"`
}

type DocumentPosition struct {
	BlockAnchor string `json:"block_anchor,omitempty"`
	StartOffset *int   `json:"start_offset,omitempty"`
	EndOffset   *int   `json:"end_offset,omitempty"`
}

type CaptureAnnotation struct {
	AnnotationID string             `json:"annotation_id"`
	Kind         string             `json:"kind"`
	Text         string             `json:"text"`
	Selector     *TextQuoteSelector `json:"selector,omitempty"`
	Position     *DocumentPosition  `json:"position,omitempty"`
}

type ContractWarning struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	SubjectID string `json:"subject_id,omitempty"`
}

type Digest struct {
	Algorithm string `json:"algorithm"`
	Value     string `json:"value"`
}

type CaptureAssetVariant struct {
	ClientVariantID    string             `json:"client_variant_id"`
	Kind               string             `json:"kind"`
	SourceURL          string             `json:"source_url,omitempty"`
	SourceExpiresAt    *time.Time         `json:"source_expires_at,omitempty"`
	MIMEType           string             `json:"mime_type,omitempty"`
	Width              *int               `json:"width,omitempty"`
	Height             *int               `json:"height,omitempty"`
	DurationSeconds    *float64           `json:"duration_seconds,omitempty"`
	ByteSize           *int64             `json:"byte_size,omitempty"`
	Digest             *Digest            `json:"digest,omitempty"`
	TransferPreference string             `json:"transfer_preference"`
	RequestedCustody   string             `json:"requested_custody"`
	Extensions         ProviderExtensions `json:"extensions,omitempty"`
}

type CaptureMediaItem struct {
	ClientMediaID   string                `json:"client_media_id"`
	ProviderMediaID string                `json:"provider_media_id,omitempty"`
	Kind            string                `json:"kind"`
	Role            string                `json:"role"`
	Position        int                   `json:"position"`
	SourceLocator   string                `json:"source_locator,omitempty"`
	Width           *int                  `json:"width,omitempty"`
	Height          *int                  `json:"height,omitempty"`
	DurationSeconds *float64              `json:"duration_seconds,omitempty"`
	PageCount       *int                  `json:"page_count,omitempty"`
	AltText         string                `json:"alt_text,omitempty"`
	Caption         string                `json:"caption,omitempty"`
	SourceContext   string                `json:"source_context,omitempty"`
	DefaultCustody  string                `json:"default_custody,omitempty"`
	Variants        []CaptureAssetVariant `json:"variants"`
	Extensions      ProviderExtensions    `json:"extensions,omitempty"`
}

type ExtractionReport struct {
	Adapter              string             `json:"adapter"`
	AdapterVersion       string             `json:"adapter_version"`
	ObservedCapabilities []string           `json:"observed_capabilities"`
	Warnings             []ContractWarning  `json:"warnings"`
	Extensions           ProviderExtensions `json:"extensions,omitempty"`
}

type PageContext struct {
	DocumentURL      string `json:"document_url,omitempty"`
	DocumentTitle    string `json:"document_title,omitempty"`
	SelectionPresent *bool  `json:"selection_present,omitempty"`
}

type CaptureEnvelope struct {
	SchemaVersion string              `json:"schema_version"`
	CaptureID     string              `json:"capture_id"`
	CapturedAt    time.Time           `json:"captured_at"`
	PrincipalID   string              `json:"principal_id"`
	Client        ClientInfo          `json:"client"`
	Source        SourceIdentity      `json:"source"`
	Document      DocumentObservation `json:"document"`
	Tags          []string            `json:"tags"`
	Annotations   []CaptureAnnotation `json:"annotations"`
	Media         []CaptureMediaItem  `json:"media"`
	Extraction    ExtractionReport    `json:"extraction"`
	PageContext   *PageContext        `json:"page_context,omitempty"`
	Extensions    ProviderExtensions  `json:"extensions,omitempty"`
}

type AssetInstruction struct {
	ClientVariantID string  `json:"client_variant_id"`
	AssetVariantID  string  `json:"asset_variant_id,omitempty"`
	Action          string  `json:"action"`
	UploadHref      string  `json:"upload_href,omitempty"`
	ExpectedDigest  *Digest `json:"expected_digest,omitempty"`
	Digest          *Digest `json:"digest,omitempty"`
	Reason          string  `json:"reason,omitempty"`
}

type AssetOutcome struct {
	ClientVariantID string  `json:"client_variant_id"`
	Outcome         string  `json:"outcome"`
	Digest          *Digest `json:"digest,omitempty"`
	ByteSize        *int64  `json:"byte_size,omitempty"`
	Reason          string  `json:"reason,omitempty"`
	Retryable       *bool   `json:"retryable,omitempty"`
}

type CaptureCompletionRequest struct {
	SchemaVersion  string            `json:"schema_version"`
	IdempotencyKey string            `json:"idempotency_key"`
	Assets         []AssetOutcome    `json:"assets"`
	Warnings       []ContractWarning `json:"warnings"`
}

type CaptureStatus struct {
	SchemaVersion        string            `json:"schema_version"`
	CaptureID            string            `json:"capture_id"`
	FragmentID           string            `json:"fragment_id"`
	FragmentRevisionID   string            `json:"fragment_revision_id"`
	CaptureAttemptID     string            `json:"capture_attempt_id"`
	Completion           string            `json:"completion"`
	Assets               []AssetOutcome    `json:"assets"`
	EnrichmentInProgress bool              `json:"enrichment_in_progress"`
	Warnings             []ContractWarning `json:"warnings"`
}

type CaptureManifestResponse struct {
	SchemaVersion      string             `json:"schema_version"`
	CaptureID          string             `json:"capture_id"`
	FragmentID         string             `json:"fragment_id"`
	FragmentRevisionID string             `json:"fragment_revision_id"`
	CaptureAttemptID   string             `json:"capture_attempt_id"`
	Completion         string             `json:"completion"`
	IdempotentReplay   bool               `json:"idempotent_replay"`
	AssetInstructions  []AssetInstruction `json:"asset_instructions"`
	Warnings           []ContractWarning  `json:"warnings"`
	// ReaderItem is the Reader projection of the accepted capture, kept as raw
	// JSON: it is defined by schema/reader-item.schema.json and this package
	// has no Reader types.
	ReaderItem json.RawMessage `json:"reader_item"`
}

type FieldViolation struct {
	Pointer string `json:"pointer"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type APIProblem struct {
	Type      string           `json:"type"`
	Title     string           `json:"title"`
	Status    int              `json:"status"`
	Detail    string           `json:"detail,omitempty"`
	Instance  string           `json:"instance,omitempty"`
	Code      string           `json:"code"`
	Errors    []FieldViolation `json:"errors,omitempty"`
	Retryable *bool            `json:"retryable,omitempty"`
	RequestID string           `json:"request_id,omitempty"`
}

type ContractCapability struct {
	Name             string   `json:"name"`
	AcceptedVersions []string `json:"accepted_versions"`
	PreferredVersion string   `json:"preferred_version"`
	SchemaID         string   `json:"schema_id"`
}

type OperationReadiness struct {
	CaptureManifest       bool `json:"capture_manifest"`
	AssetUpload           bool `json:"asset_upload"`
	CaptureCompletion     bool `json:"capture_completion"`
	ReaderQuery           bool `json:"reader_query"`
	ReaderCommands        bool `json:"reader_commands"`
	ReaderContext         bool `json:"reader_context"`
	ConversationReference bool `json:"conversation_reference"`
}

type CaptureCapabilities struct {
	MediaKinds          []string `json:"media_kinds"`
	VariantKinds        []string `json:"variant_kinds"`
	CustodyModes        []string `json:"custody_modes"`
	TransferPreferences []string `json:"transfer_preferences"`
	MaxManifestBytes    *int64   `json:"max_manifest_bytes,omitempty"`
	MaxAssetBytes       *int64   `json:"max_asset_bytes,omitempty"`
}

type ProviderCapability struct {
	Provider     string   `json:"provider"`
	Capabilities []string `json:"capabilities"`
	Available    bool     `json:"available"`
}

type OptionalToolCapability struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Version   string `json:"version,omitempty"`
}

type CapabilityDiscovery struct {
	SchemaVersion string               `json:"schema_version"`
	ServerVersion string               `json:"server_version"`
	Contracts     []ContractCapability `json:"contracts"`
	Operations    OperationReadiness   `json:"operations"`
	Capture       CaptureCapabilities  `json:"capture"`
	// Reader is the Reader block of capability discovery, kept as raw JSON
	// (see schema/capabilities.schema.json); this package has no Reader types.
	Reader        json.RawMessage          `json:"reader"`
	Providers     []ProviderCapability     `json:"providers"`
	OptionalTools []OptionalToolCapability `json:"optional_tools"`
}
