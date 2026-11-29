package pipeline

import (
	"github.com/hollis-labs/libs/agent/desk"
	"time"
)

const (
	DecisionSchema  = "pipeline.decision/1"
	DecisionsSchema = "pipeline.decisions/1"
	EventSchema     = "pipeline.event/1"
	GapSchema       = "pipeline.gap/1"
	FeedbackSchema  = "pipeline.feedback/1"
	PolicySchema    = "pipeline.policy/1"
	AckSchema       = "pipeline.policy.ack/1"
	SyncSchema      = "pipeline.policy.sync/1"
	EffectiveSchema = "pipeline.effective/1"
	DenialSchema    = "pipeline.denial/1"
	CandidateSchema = "pipeline.candidate/1"
	ReplaySchema    = "pipeline.replay/1"
	ApprovalSchema  = "pipeline.approval/1"
	ErrorSchema     = "pipeline.error/1"
)

// SafetyFloor returns a fresh copy of the mandatory shared floor. Enforcers
// union this with their own floor; a bundle cannot subtract either floor.
func SafetyFloor() []string { return []string{"card_ask", "card_show", "card_update", "cite_resolve"} }

type Subject struct {
	Kind string `json:"kind" enum:"message,approval,error,card"`
	Key  string `json:"key"`
}
type Alternative struct {
	Label string  `json:"label"`
	P     float64 `json:"p"`
}
type Gate struct {
	Gate      string  `json:"gate" enum:"off,shadow,suggest,auto"`
	Outcome   string  `json:"outcome" enum:"record,suggest,apply"`
	Threshold float64 `json:"threshold"`
}
type Facet struct {
	Facet string        `json:"facet" enum:"kind,urgency"`
	Label string        `json:"label"`
	P     float64       `json:"p"`
	Judge string        `json:"judge"`
	Alts  []Alternative `json:"alts"`
	Gate  Gate          `json:"gate"`
}
type Output struct {
	Excerpt   string `json:"excerpt"`
	Chars     int    `json:"chars"`
	SHA256    string `json:"sha256"`
	ToolCalls int    `json:"tool_calls"`
	KindHint  string `json:"kind_hint" enum:"assistant_text,approval,error,question,card"`
}
type DecisionContext struct {
	SnapshotID       string `json:"snapshot_id"`
	Name             string `json:"name"`
	Why              string `json:"why" enum:"default,pinned,accepted-suggestion"`
	Scope            Scope  `json:"scope"`
	RequiredRevision uint64 `json:"required_revision"`
	Stale            bool   `json:"stale"`
}
type DecisionPolicy struct {
	Revision uint64 `json:"revision"`
	Digest   string `json:"digest"`
	Layer    string `json:"layer"`
	Rule     string `json:"rule"`
	Why      string `json:"why"`
}
type Outcome struct {
	Action    string `json:"action" enum:"now,merge,hold,digest,file"`
	Transform string `json:"transform" enum:"none,card,summary"`
	Topic     string `json:"topic"`
	Release   string `json:"release"`
}
type Basis struct {
	Classifier string `json:"classifier"`
	Delivery   string `json:"delivery"`
	Steer      string `json:"steer"`
}
type Decision struct {
	Schema             string          `json:"schema" enum:"pipeline.decision/1"`
	ID                 string          `json:"id"`
	Sequence           uint64          `json:"sequence"`
	ObservedAt         time.Time       `json:"observed_at"`
	CreatedAt          time.Time       `json:"created_at"`
	Mode               string          `json:"mode" enum:"shadow"`
	Seat               string          `json:"seat"`
	Session            string          `json:"session"`
	ConversationID     string          `json:"conversation_id"`
	RunID              *string         `json:"run_id"`
	SourceRunID        *string         `json:"source_run_id"`
	Correlation        string          `json:"correlation" enum:"run,recovered"`
	Subject            Subject         `json:"subject"`
	MessageID          string          `json:"message_id"`
	PartIDs            []string        `json:"part_ids"`
	Completeness       string          `json:"completeness" enum:"complete,aborted,errored,recovered"`
	Output             Output          `json:"output"`
	Classified         []Facet         `json:"classified"`
	Confidence         float64         `json:"confidence"`
	GatingFacet        string          `json:"gating_facet"`
	Context            DecisionContext `json:"context"`
	Policy             DecisionPolicy  `json:"policy"`
	WouldDo            Outcome         `json:"would_do"`
	Applied            *Outcome        `json:"applied"`
	MustSurface        bool            `json:"must_surface"`
	MustSurfaceReasons []string        `json:"must_surface_reasons"`
	Basis              Basis           `json:"basis"`
}
type DecisionSummary struct {
	Decision
	FeedbackCount int    `json:"feedback_count"`
	LastVerdict   string `json:"last_verdict,omitempty" enum:"right,wrong"`
}
type Decisions struct {
	Schema     string            `json:"schema" enum:"pipeline.decisions/1"`
	Decisions  []DecisionSummary `json:"decisions"`
	Head       uint64            `json:"head"`
	NextBefore uint64            `json:"next_before"`
	HasMore    bool              `json:"has_more"`
}
type DecisionDetail struct {
	Decision   Decision   `json:"decision"`
	Feedback   []Feedback `json:"feedback"`
	Candidates []string   `json:"candidates"`
}
type Correction struct {
	Kind      string `json:"kind,omitempty" enum:"result,failure,question,progress,notice"`
	Urgency   string `json:"urgency,omitempty" enum:"low,normal,high,critical"`
	Action    string `json:"action,omitempty" enum:"now,merge,hold,digest,file"`
	Transform string `json:"transform,omitempty" enum:"none,card,summary"`
	Topic     string `json:"topic,omitempty"`
}
type FeedbackRequest struct {
	ClientRequestID string     `json:"client_request_id"`
	Verdict         string     `json:"verdict" enum:"right,wrong"`
	Reasons         []string   `json:"reasons"`
	Corrected       Correction `json:"corrected"`
	Comment         string     `json:"comment"`
	Scope           string     `json:"scope" enum:"log-only"`
}
type Feedback struct {
	Schema     string     `json:"schema" enum:"pipeline.feedback/1"`
	ID         string     `json:"id"`
	DecisionID string     `json:"decision_id"`
	At         time.Time  `json:"at"`
	Actor      string     `json:"actor"`
	Verdict    string     `json:"verdict" enum:"right,wrong"`
	Reasons    []string   `json:"reasons"`
	Corrected  Correction `json:"corrected"`
	Comment    string     `json:"comment"`
	Scope      string     `json:"scope" enum:"log-only"`
	Replayed   bool       `json:"replayed"`
}
type Hello struct {
	Head           uint64 `json:"head"`
	PolicyRevision uint64 `json:"policy_revision"`
	PolicyDigest   string `json:"policy_digest"`
	Instance       string `json:"instance"`
}
type Gap struct {
	Schema    string    `json:"schema" enum:"pipeline.gap/1"`
	ID        string    `json:"id"`
	At        time.Time `json:"at"`
	Seat      string    `json:"seat"`
	Session   string    `json:"session"`
	RunID     *string   `json:"run_id"`
	MessageID string    `json:"message_id,omitempty"`
	Reason    string    `json:"reason" enum:"overload,oversize,store_error,off,tainted"`
}

// Event carries exactly one payload selected by Type. Retention gaps use the
// envelope's From, To and Reason instead of an observation Gap payload.
type Event struct {
	Schema         string    `json:"schema" enum:"pipeline.event/1"`
	Seq            uint64    `json:"seq"`
	Type           string    `json:"type" enum:"hello,decision.created,feedback.recorded,policy.applied,denial.recorded,gap"`
	At             time.Time `json:"at"`
	Seat           string    `json:"seat,omitempty"`
	Session        string    `json:"session,omitempty"`
	ConversationID string    `json:"conversation_id,omitempty"`
	RunID          *string   `json:"run_id,omitempty"`
	MessageID      string    `json:"message_id,omitempty"`
	DecisionID     string    `json:"decision_id,omitempty"`
	Hello          *Hello    `json:"hello,omitempty"`
	Decision       *Decision `json:"decision,omitempty"`
	Feedback       *Feedback `json:"feedback,omitempty"`
	Policy         *Ack      `json:"policy,omitempty"`
	Denial         *Denial   `json:"denial,omitempty"`
	Gap            *Gap      `json:"gap,omitempty"`
	From           *uint64   `json:"from,omitempty"`
	To             *uint64   `json:"to,omitempty"`
	Reason         string    `json:"reason,omitempty" enum:"retention"`
}

type PolicyBundle struct {
	Schema     string                 `json:"schema" enum:"pipeline.policy/1"`
	Writer     string                 `json:"writer"`
	Revision   uint64                 `json:"revision"`
	CreatedAt  time.Time              `json:"created_at"`
	Digest     string                 `json:"digest"`
	Mode       string                 `json:"mode" enum:"off,shadow"`
	Facets     map[string]FacetPolicy `json:"facets"`
	Delivery   Delivery               `json:"delivery"`
	OwnerRules []ClassRule            `json:"owner_rules"`
	Floor      []string               `json:"floor"`
	Scopes     []ScopedSnapshot       `json:"scopes"`
}
type FacetPolicy struct {
	Gate      string  `json:"gate" enum:"off,shadow,suggest,auto"`
	Threshold float64 `json:"threshold"`
}
type Delivery struct {
	Module desk.Policy            `json:"module"`
	App    desk.Policy            `json:"app"`
	Owner  desk.Policy            `json:"owner"`
	Named  map[string]desk.Policy `json:"named"`
}
type ClassRule struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Why        string `json:"why"`
	Enabled    bool   `json:"enabled"`
	Seat       string `json:"seat"`
	KindHint   string `json:"kind_hint" enum:",assistant_text,approval,error,question,card"`
	Contains   string `json:"contains"`
	Kind       string `json:"kind" enum:"result,failure,question,progress,notice"`
	Urgency    string `json:"urgency" enum:"low,normal,high,critical"`
	NeedsOwner bool   `json:"needs_owner"`
}
type Scope struct {
	Kind string `json:"kind" enum:"default,seat,session"`
	ID   string `json:"id,omitempty"`
}
type ScopedSnapshot struct {
	Scope      Scope           `json:"scope"`
	ValidUntil *time.Time      `json:"valid_until,omitempty"`
	Snapshot   ContextSnapshot `json:"snapshot"`
}
type SnapshotSource struct {
	Name  string `json:"name"`
	Layer string `json:"layer" enum:"default,module,app,owner"`
	PinID string `json:"pin_id,omitempty"`
}
type ContextSnapshot struct {
	ID              string           `json:"id"`
	Name            string           `json:"name"`
	Why             string           `json:"why" enum:"default,pinned,accepted-suggestion"`
	Sources         []SnapshotSource `json:"sources"`
	Slots           []string         `json:"slots"`
	Clues           []string         `json:"clues"`
	Delivery        string           `json:"delivery"`
	ToolsRestricted bool             `json:"tools_restricted"`
	ToolsOnly       []string         `json:"tools_only"`
}
type AckEffects struct {
	Mode             string `json:"mode" enum:"off,shadow"`
	Scopes           int    `json:"scopes"`
	RestrictedScopes int    `json:"restricted_scopes"`
}
type Ack struct {
	Schema          string     `json:"schema" enum:"pipeline.policy.ack/1"`
	AppliedRevision uint64     `json:"applied_revision"`
	AppliedDigest   string     `json:"applied_digest"`
	AppliedAt       time.Time  `json:"applied_at"`
	Replayed        bool       `json:"replayed"`
	Effects         AckEffects `json:"effects"`
}
type PolicyState struct {
	Schema          string       `json:"schema" enum:"pipeline.policy/1"`
	Writer          string       `json:"writer"`
	AppliedRevision uint64       `json:"applied_revision"`
	AppliedDigest   string       `json:"applied_digest"`
	AppliedAt       time.Time    `json:"applied_at"`
	Bundle          PolicyBundle `json:"bundle"`
}
type HostSync struct {
	Host            string     `json:"host"`
	SavedRevision   uint64     `json:"saved_revision"`
	AppliedRevision uint64     `json:"applied_revision"`
	AppliedAt       *time.Time `json:"applied_at"`
	State           string     `json:"state" enum:"in_sync,pending,unreachable,rejected,unsupported"`
	LastError       *string    `json:"last_error"`
	LastAttemptAt   *time.Time `json:"last_attempt_at"`
	NextAttemptAt   *time.Time `json:"next_attempt_at"`
}
type PolicySync struct {
	Schema string     `json:"schema" enum:"pipeline.policy.sync/1"`
	Hosts  []HostSync `json:"hosts"`
}
type EffectiveSnapshot struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	ToolsRestricted bool   `json:"tools_restricted"`
}
type EffectiveSession struct {
	AskGated bool `json:"ask_gated"`
}
type EffectiveTool struct {
	Name      string `json:"name"`
	Transport string `json:"transport" enum:"mcp-proxy,native,external-mcp"`
	Allowed   bool   `json:"allowed"`
	Floor     bool   `json:"floor"`
	Status    string `json:"status" enum:"enforced,denied-on-ask,advisory"`
}
type PolicyEffective struct {
	Schema          string            `json:"schema" enum:"pipeline.effective/1"`
	AppliedRevision uint64            `json:"applied_revision"`
	Scope           Scope             `json:"scope"`
	Snapshot        EffectiveSnapshot `json:"snapshot"`
	Session         EffectiveSession  `json:"session"`
	Tools           []EffectiveTool   `json:"tools"`
	Limits          []string          `json:"limits"`
}
type Denial struct {
	Schema         string    `json:"schema" enum:"pipeline.denial/1"`
	ID             string    `json:"id"`
	At             time.Time `json:"at"`
	Runtime        string    `json:"runtime"`
	Seat           string    `json:"seat"`
	Session        string    `json:"session"`
	ConversationID string    `json:"conversation_id"`
	RunID          string    `json:"run_id"`
	CallID         string    `json:"call_id"`
	Tool           string    `json:"tool"`
	Transport      string    `json:"transport" enum:"mcp-proxy,native,external-mcp"`
	Enforcement    string    `json:"enforcement" enum:"offer-filter,call-deny,permission-deny"`
	SnapshotID     string    `json:"snapshot_id"`
	PolicyRevision uint64    `json:"policy_revision"`
	Reason         string    `json:"reason"`
}
type Denials struct {
	Denials []Denial `json:"denials"`
}

type Base struct {
	Revision uint64 `json:"revision"`
	Digest   string `json:"digest"`
}
type Author struct {
	Kind string `json:"kind" enum:"owner,deriver,agent"`
	ID   string `json:"id"`
}
type Origin struct {
	DecisionID string `json:"decision_id"`
	FeedbackID string `json:"feedback_id"`
}

// PatchOp is a closed tagged union. Index inserts a rule at that position;
// RuleID identifies an existing owner rule; Name identifies a delivery rule.
// Pointer payloads distinguish an absent value from an explicit zero value.
type PatchOp struct {
	Op           string       `json:"op" enum:"add_owner_rule,update_owner_rule,remove_owner_rule,set_facet,add_delivery_rule,remove_delivery_rule"`
	Index        *int         `json:"index,omitempty"`
	Rule         *ClassRule   `json:"rule,omitempty"`
	RuleID       string       `json:"rule_id,omitempty"`
	Facet        string       `json:"facet,omitempty" enum:"kind,urgency"`
	Policy       *FacetPolicy `json:"policy,omitempty"`
	DeliveryRule *desk.Rule   `json:"delivery_rule,omitempty"`
	Name         string       `json:"name,omitempty"`
}
type Candidate struct {
	Schema   string    `json:"schema" enum:"pipeline.candidate/1"`
	ID       string    `json:"id"`
	Revision uint64    `json:"revision"`
	State    string    `json:"state" enum:"draft,replayed,pending,approved,applied,stale,failed,declined,superseded,expired"`
	Author   Author    `json:"author"`
	Origin   Origin    `json:"origin"`
	Base     Base      `json:"base"`
	Ops      []PatchOp `json:"ops"`
	Comment  string    `json:"comment"`
}
type ReplayRequest struct {
	Base            Base      `json:"base"`
	Ops             []PatchOp `json:"ops"`
	Limit           int       `json:"limit,omitempty"`
	FocusDecisionID string    `json:"focus_decision_id,omitempty"`
}
type ReplayOmission struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}
type ReplayWindow struct {
	Requested     int              `json:"requested"`
	Considered    int              `json:"considered"`
	Replayable    int              `json:"replayable"`
	NotReplayable []ReplayOmission `json:"not_replayable"`
	FromSequence  uint64           `json:"from_sequence"`
	ToSequence    uint64           `json:"to_sequence"`
}
type BaselineDrift struct {
	Mismatches int `json:"mismatches"`
}
type ReplayOutcome struct {
	Kind       string  `json:"kind" enum:"result,failure,question,progress,notice"`
	Urgency    string  `json:"urgency" enum:"low,normal,high,critical"`
	Action     string  `json:"action" enum:"now,merge,hold,digest,file"`
	Confidence float64 `json:"confidence"`
}
type ReplayFocus struct {
	DecisionID string        `json:"decision_id"`
	Before     ReplayOutcome `json:"before"`
	After      ReplayOutcome `json:"after"`
	Changed    bool          `json:"changed"`
}
type Transition struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Count int    `json:"count"`
}
type ReplayOutcomes struct {
	Unchanged   int          `json:"unchanged"`
	Changed     int          `json:"changed"`
	Transitions []Transition `json:"transitions"`
}
type FeedbackAgreement struct {
	WithFeedback int `json:"with_feedback"`
	Fixed        int `json:"fixed"`
	Broke        int `json:"broke"`
	StillWrong   int `json:"still_wrong"`
	StillRight   int `json:"still_right"`
}
type ReplayConfidence struct {
	Kind       string  `json:"kind" enum:"heuristic_rule_confidence"`
	MeanBefore float64 `json:"mean_before"`
	MeanAfter  float64 `json:"mean_after"`
}
type ReplaySample struct {
	DecisionID string `json:"decision_id"`
	Before     string `json:"before"`
	After      string `json:"after"`
	Feedback   string `json:"feedback"`
}
type ReplayReport struct {
	Schema                string            `json:"schema" enum:"pipeline.replay/1"`
	ID                    string            `json:"id"`
	Digest                string            `json:"digest"`
	Base                  Base              `json:"base"`
	CandidateDigest       string            `json:"candidate_digest"`
	AfterDigest           string            `json:"after_digest"`
	Decider               Basis             `json:"decider"`
	Window                ReplayWindow      `json:"window"`
	BaselineDrift         BaselineDrift     `json:"baseline_drift"`
	Focus                 *ReplayFocus      `json:"focus"`
	Outcomes              ReplayOutcomes    `json:"outcomes"`
	FeedbackAgreement     FeedbackAgreement `json:"feedback_agreement"`
	Confidence            ReplayConfidence  `json:"confidence"`
	MustSurfaceViolations int               `json:"must_surface_violations"`
	Sample                []ReplaySample    `json:"sample"`
}
type Approval struct {
	Schema            string    `json:"schema" enum:"pipeline.approval/1"`
	ID                string    `json:"id"`
	CandidateID       string    `json:"candidate_id"`
	CandidateRevision uint64    `json:"candidate_revision"`
	CandidateDigest   string    `json:"candidate_digest"`
	Base              Base      `json:"base"`
	ReplayID          string    `json:"replay_id"`
	ReplayDigest      string    `json:"replay_digest"`
	AfterDigest       string    `json:"after_digest"`
	State             string    `json:"state" enum:"pending,approved,applied,stale,failed,declined,superseded,expired"`
	CardID            string    `json:"card_id"`
	CreatedAt         time.Time `json:"created_at"`
	AppliedRevision   *uint64   `json:"applied_revision,omitempty"`
}
type Error struct {
	Schema    string         `json:"schema" enum:"pipeline.error/1"`
	Code      string         `json:"code" enum:"invalid_request,unauthorized,not_found,stale_revision,writer_mismatch,digest_mismatch,base_unavailable,unsupported_gate,scope_unsupported,payload_too_large,unavailable"`
	Message   string         `json:"message"`
	Retryable bool           `json:"retryable"`
	Details   map[string]any `json:"details"`
}

func (e Error) Error() string { return e.Code + ": " + e.Message }
