package directives

// Version names the output contract a [Result] follows.
const Version = "directives/1"

// Category is what a command does.
type Category string

const (
	// Structure commands split the input into segments.
	Structure Category = "structure"
	// Action commands say what to do with their scope.
	Action Category = "action"
	// Config commands set cascading settings on the enclosing segment.
	Config Category = "config"
	// Meta commands talk about other directives (for example retry).
	Meta Category = "meta"
)

// Status is the confidence bucket of a reported directive.
type Status string

const (
	// Accepted directives scored at or above the accept threshold.
	Accepted Status = "accepted"
	// Review directives scored between the review and accept thresholds:
	// a person should confirm them before anything acts on them.
	Review Status = "review"
)

// SegmentKind is the kind of a segment.
type SegmentKind string

const (
	// Topic segments are top-level; a new topic closes the previous one.
	Topic SegmentKind = "topic"
	// Context segments are explicit frames, closed by context_end.
	Context SegmentKind = "context"
	// Zoom segments are a nested focus, closed by zoom_out.
	Zoom SegmentKind = "zoom"
	// Implicit is the document-level segment that holds config set while
	// no other segment is open. It is never a parent and never a scope.
	Implicit SegmentKind = "implicit"
)

// Unit is what a position counts.
type Unit string

const (
	// UnitLine positions count lines of a plain-text input.
	UnitLine Unit = "line"
	// UnitTurn positions count lines within one turn of a turn input.
	UnitTurn Unit = "turn"
)

// Severity grades a diagnostic.
type Severity string

const (
	// Warning means the input is malformed but parsing went on.
	Warning Severity = "warning"
	// Info reports a decision, such as a dropped low-confidence line.
	Info Severity = "info"
)

// Position is a place in the input. Line is 1-based: within the text for
// [UnitLine], within the turn named by TurnID for [UnitTurn]. Col is the
// 1-based column in Unicode code points; it is set only on a directive's
// own position (the column of its "::").
type Position struct {
	Unit   Unit   `json:"unit"`
	TurnID string `json:"turn_id,omitempty"`
	Line   int    `json:"line"`
	Col    int    `json:"col,omitempty"`
}

// Span is an inclusive range of whole lines. It may cross turns.
type Span struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Directive is one directive line the parser kept (accepted or review).
type Directive struct {
	// ID is "d1", "d2", ... in input order, unique within the result.
	ID string `json:"id"`
	// Command is the command as written.
	Command string `json:"command"`
	// Canonical is the command with aliases resolved. For an unknown
	// command it equals Command.
	Canonical string   `json:"canonical"`
	Category  Category `json:"category"`
	// MapsTo is the registry's opaque mapping for the command, if any.
	MapsTo string `json:"maps_to,omitempty"`
	// Args are the key=value pairs after the command, unquoted.
	Args map[string]string `json:"args,omitempty"`
	// Prompt is the rest of the line, verbatim apart from surrounding
	// whitespace.
	Prompt string `json:"prompt"`
	// Tags are the #tag and +tag tokens found in the prompt, with their
	// sigil, in order and without duplicates. Off with Options.NoLineTags.
	Tags     []string `json:"tags,omitempty"`
	Position Position `json:"position"`
	// SegmentID is the segment the directive belongs to: the segment it
	// opens or closes for a structure directive, otherwise the innermost
	// open segment (empty when none is open).
	SegmentID string `json:"segment_id,omitempty"`
	// Scope is the text an action or unknown command refers to by default.
	// Nil when that text is empty, and for structure, config and meta
	// directives.
	Scope *Span `json:"scope,omitempty"`
	// Config is the cascaded config in effect at an action or meta
	// directive, outermost first, innermost winning.
	Config     map[string]string `json:"config,omitempty"`
	Confidence float64           `json:"confidence"`
	Status     Status            `json:"status"`
	// Reasons are the signals that lowered Confidence, as codes such as
	// "unknown_command" or "missing_arg:due". Empty at confidence 1.
	Reasons []string `json:"reasons,omitempty"`
	// Hash is the idempotency hash; see [Hash].
	Hash string `json:"hash"`
}

// Segment is a span of input opened by a structure directive (or, for
// [Implicit], by document-level config).
type Segment struct {
	// ID is "s1", "s2", ... in the order segments open.
	ID       string      `json:"id"`
	Kind     SegmentKind `json:"kind"`
	Title    string      `json:"title,omitempty"`
	ParentID string      `json:"parent_id,omitempty"`
	// Span runs from the opening line to the closing line (or the last line
	// before the next topic, or the last line of the input).
	Span Span `json:"span"`
	// Config is what config directives set directly in this segment.
	Config map[string]string `json:"config,omitempty"`
}

// Diagnostic reports something about the input that is not a kept
// directive: a dropped candidate, an unbalanced marker, an unclosed
// segment.
type Diagnostic struct {
	Severity Severity `json:"severity"`
	Code     string   `json:"code"`
	Message  string   `json:"message"`
	Position Position `json:"position"`
	// Command is the command of the line concerned, when there is one.
	Command string `json:"command,omitempty"`
	// SegmentID names the segment concerned, when there is one.
	SegmentID string `json:"segment_id,omitempty"`
	// Confidence and Reasons are set on a dropped candidate.
	Confidence *float64 `json:"confidence,omitempty"`
	Reasons    []string `json:"reasons,omitempty"`
}

// Result is the output of [Parse]. The slices are never nil.
type Result struct {
	Version     string       `json:"version"`
	Directives  []Directive  `json:"directives"`
	Segments    []Segment    `json:"segments"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// Turn is one message of a conversation.
type Turn struct {
	// ID names the turn in positions. When empty, the parser uses "#n",
	// n being the 1-based index of the turn.
	ID   string `json:"id,omitempty"`
	Role string `json:"role,omitempty"`
	Text string `json:"text"`
}

// Input is plain text or a sequence of turns. When Turns is non-nil the
// input is the turns and Text is ignored.
type Input struct {
	Text  string `json:"text,omitempty"`
	Turns []Turn `json:"turns,omitempty"`
}

// Text returns a plain-text input.
func Text(s string) Input { return Input{Text: s} }

// Turns returns a turn input.
func Turns(turns ...Turn) Input {
	if turns == nil {
		turns = []Turn{}
	}
	return Input{Turns: turns}
}
