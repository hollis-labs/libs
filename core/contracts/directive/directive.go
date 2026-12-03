// Package directive is the directives/1 contract: the result of parsing
// directives (signature-marked "::command" lines in conversations and
// documents) and the command registry a parser reads.
//
// A [Result] holds the directives found ([Directive]), the segments that
// structure directives split the input into ([Segment]) and diagnostics
// ([Diagnostic]). A [Registry] defines the commands: name, aliases,
// category, structure role, argument schema, description and an opaque
// maps_to for the consumer.
//
// The JSON Schema (draft 2020-12) is embedded as schemas/directives-1.json.
// The document validates a Result; its $defs hold one definition per part
// (result, directive, segment, diagnostic, position, span, registry,
// command, arg_schema, arg). Parsing is strict: the schema, then a decode
// that rejects unknown fields. The definition hash ([Hash]) is the
// lowercase hex SHA-256 of the RFC 8785 (JCS) form of the schema document;
// it changes whenever the contract does.
//
// The package holds types and validation only. The parser lives in the
// core/directives module.
package directive

import (
	_ "embed"
	"slices"
)

const (
	// Version names the result contract; it is a Result's "version".
	Version = "directives/1"
	// RegistryVersion is the registry format version.
	RegistryVersion = 1
)

//go:embed schemas/directives-1.json
var schema []byte

// Schema returns a copy of the contract's JSON Schema document.
func Schema() []byte { return slices.Clone(schema) }

// Category is what a command does.
type Category string

const (
	Structure Category = "structure"
	Action    Category = "action"
	Config    Category = "config"
	Meta      Category = "meta"
)

// Status is the confidence bucket of a directive.
type Status string

const (
	Accepted Status = "accepted"
	Review   Status = "review"
)

// SegmentKind is the kind of a segment.
type SegmentKind string

const (
	Topic    SegmentKind = "topic"
	Context  SegmentKind = "context"
	Zoom     SegmentKind = "zoom"
	Implicit SegmentKind = "implicit"
)

// Unit is what a position counts.
type Unit string

const (
	UnitLine Unit = "line"
	UnitTurn Unit = "turn"
)

// Severity grades a diagnostic.
type Severity string

const (
	Warning Severity = "warning"
	Info    Severity = "info"
)

// StructureRole binds a structure command to what it does.
type StructureRole string

const (
	RoleTopic        StructureRole = "topic"
	RoleContextStart StructureRole = "context_start"
	RoleContextEnd   StructureRole = "context_end"
	RoleZoom         StructureRole = "zoom"
	RoleZoomOut      StructureRole = "zoom_out"
)

// ArgType is the type an argument value must parse as.
type ArgType string

const (
	ArgString ArgType = "string"
	ArgInt    ArgType = "int"
	ArgNumber ArgType = "number"
	ArgBool   ArgType = "bool"
)

// Position is a place in the input. Line is 1-based within the text
// (unit "line") or within the turn named by TurnID (unit "turn"). Col is
// the 1-based column in Unicode code points, set on a directive's own
// position.
type Position struct {
	Unit   Unit   `json:"unit"`
	TurnID string `json:"turn_id,omitempty"`
	Line   int    `json:"line"`
	Col    int    `json:"col,omitempty"`
}

// Span is an inclusive range of whole lines; it may cross turns.
type Span struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Directive is one directive kept by a parse (accepted or review).
type Directive struct {
	ID         string            `json:"id"`
	Command    string            `json:"command"`
	Canonical  string            `json:"canonical"`
	Category   Category          `json:"category"`
	MapsTo     string            `json:"maps_to,omitempty"`
	Args       map[string]string `json:"args,omitempty"`
	Prompt     string            `json:"prompt"`
	Tags       []string          `json:"tags,omitempty"`
	Position   Position          `json:"position"`
	SegmentID  string            `json:"segment_id,omitempty"`
	Scope      *Span             `json:"scope,omitempty"`
	Config     map[string]string `json:"config,omitempty"`
	Confidence float64           `json:"confidence"`
	Status     Status            `json:"status"`
	Reasons    []string          `json:"reasons,omitempty"`
	Hash       string            `json:"hash"`
}

// Segment is a span of input opened by a structure directive, or the
// implicit document-level segment that holds top-level config.
type Segment struct {
	ID       string            `json:"id"`
	Kind     SegmentKind       `json:"kind"`
	Title    string            `json:"title,omitempty"`
	ParentID string            `json:"parent_id,omitempty"`
	Span     Span              `json:"span"`
	Config   map[string]string `json:"config,omitempty"`
}

// Diagnostic reports something that is not a kept directive.
type Diagnostic struct {
	Severity   Severity `json:"severity"`
	Code       string   `json:"code"`
	Message    string   `json:"message"`
	Position   Position `json:"position"`
	Command    string   `json:"command,omitempty"`
	SegmentID  string   `json:"segment_id,omitempty"`
	Confidence *float64 `json:"confidence,omitempty"`
	Reasons    []string `json:"reasons,omitempty"`
}

// Result is the output of a parse.
type Result struct {
	Version     string       `json:"version"`
	Directives  []Directive  `json:"directives"`
	Segments    []Segment    `json:"segments"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// Registry is a set of commands.
type Registry struct {
	Version  int       `json:"version"`
	Commands []Command `json:"commands"`
}

// Command defines one command.
type Command struct {
	Name        string        `json:"name"`
	Aliases     []string      `json:"aliases,omitempty"`
	Category    Category      `json:"category"`
	Structure   StructureRole `json:"structure,omitempty"`
	Args        *ArgSchema    `json:"args,omitempty"`
	Description string        `json:"description,omitempty"`
	MapsTo      string        `json:"maps_to,omitempty"`
	Disabled    bool          `json:"disabled,omitempty"`
}

// ArgSchema declares a command's arguments. Open accepts any key.
type ArgSchema struct {
	Keys []Arg `json:"keys,omitempty"`
	Open bool  `json:"open,omitempty"`
}

// Arg declares one argument.
type Arg struct {
	Name        string   `json:"name"`
	Type        ArgType  `json:"type,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Description string   `json:"description,omitempty"`
}
