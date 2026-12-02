package objects

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// Object is the envelope every object carries. Data holds the kind's typed
// fields; edges are stored outside the envelope.
type Object struct {
	ID          string          `json:"id"`
	Kind        string          `json:"kind"`
	KindVersion int             `json:"kind_version"`
	SchemaHash  string          `json:"schema_hash"`
	Namespace   string          `json:"namespace"`
	Correlation Correlation     `json:"correlation,omitzero"`
	Data        json.RawMessage `json:"data"`
	Meta        Meta            `json:"meta"`
	// Tags are the IDs of tag objects.
	Tags []string `json:"tags,omitempty"`
}

// KindRef returns the kind and version the object claims.
func (o Object) KindRef() KindRef { return KindRef{o.Kind, o.KindVersion} }

// Correlation holds the optional correlation IDs of an object.
type Correlation struct {
	Project    string `json:"project,omitempty"`
	Task       string `json:"task,omitempty"`
	Session    string `json:"session,omitempty"`
	Agent      string `json:"agent,omitempty"`
	Run        string `json:"run,omitempty"`
	Trace      string `json:"trace,omitempty"`
	Workstream string `json:"workstream,omitempty"`
}

// CorrelationField names one correlation ID.
type CorrelationField string

const (
	CorrelationProject    CorrelationField = "project"
	CorrelationTask       CorrelationField = "task"
	CorrelationSession    CorrelationField = "session"
	CorrelationAgent      CorrelationField = "agent"
	CorrelationRun        CorrelationField = "run"
	CorrelationTrace      CorrelationField = "trace"
	CorrelationWorkstream CorrelationField = "workstream"
)

// CorrelationFields returns every correlation field in a fixed order.
func CorrelationFields() []CorrelationField {
	return []CorrelationField{
		CorrelationProject, CorrelationTask, CorrelationSession, CorrelationAgent,
		CorrelationRun, CorrelationTrace, CorrelationWorkstream,
	}
}

// Get returns the value of one correlation field.
func (c Correlation) Get(f CorrelationField) string {
	switch f {
	case CorrelationProject:
		return c.Project
	case CorrelationTask:
		return c.Task
	case CorrelationSession:
		return c.Session
	case CorrelationAgent:
		return c.Agent
	case CorrelationRun:
		return c.Run
	case CorrelationTrace:
		return c.Trace
	case CorrelationWorkstream:
		return c.Workstream
	}
	return ""
}

// Meta is system-owned: the engine sets it, producers do not.
type Meta struct {
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	CreatedBy string    `json:"created_by,omitempty"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	// Writer is the principal that wrote the current revision.
	Writer string `json:"writer,omitempty"`
	// Source names the producer, such as an app or an import.
	Source       string     `json:"source,omitempty"`
	Revision     int64      `json:"revision"`
	TombstonedAt *time.Time `json:"tombstoned_at,omitempty"`
	// TombstonedBy is the principal that tombstoned the object. It is set
	// only with TombstonedAt.
	TombstonedBy string `json:"tombstoned_by,omitempty"`
}

// NewID returns a new ULID string.
func NewID() string { return ulid.Make().String() }

// ParseObject validates a JSON envelope against [EnvelopeSchema], decodes it
// strictly and checks it as [Object.Validate] does. It does not check the
// data against its kind.
func ParseObject(data []byte) (Object, error) {
	if err := checkEnvelope(data); err != nil {
		return Object{}, err
	}
	var o Object
	if err := decodeStrict(data, &o); err != nil {
		return Object{}, fmt.Errorf("object: %w", err)
	}
	if err := o.check(); err != nil {
		return Object{}, err
	}
	return o, nil
}

// Validate checks the envelope: its shape against [EnvelopeSchema], a
// strict ULID, a valid kind name and definition hash, a scope-rooted
// namespace, an object for data, set timestamps and unique tag IDs. It does
// not check the data against its kind.
func (o Object) Validate() error {
	raw, err := json.Marshal(o)
	if err != nil {
		return fmt.Errorf("object: %w", err)
	}
	if err := checkEnvelope(raw); err != nil {
		return err
	}
	return o.check()
}

func checkEnvelope(data []byte) error {
	rs, err := envelopeSchema.get()
	if err != nil {
		return err
	}
	if err := validateInstance(rs, data); err != nil {
		return fmt.Errorf("object: %w", err)
	}
	return nil
}

func (o Object) check() error {
	if _, err := ulid.ParseStrict(o.ID); err != nil {
		return fmt.Errorf("object: id: %w", err)
	}
	if !ValidName(o.Kind) {
		return fmt.Errorf("object: invalid kind %q", o.Kind)
	}
	if err := ValidateNamespace(o.Namespace); err != nil {
		return fmt.Errorf("object: %w", err)
	}
	if o.Meta.CreatedAt.IsZero() || o.Meta.UpdatedAt.IsZero() {
		return errors.New("object: meta created_at and updated_at are required")
	}
	if o.Meta.UpdatedAt.Before(o.Meta.CreatedAt) {
		return errors.New("object: meta updated_at is before created_at")
	}
	if o.Meta.TombstonedBy != "" && o.Meta.TombstonedAt == nil {
		return errors.New("object: meta tombstoned_by is set without tombstoned_at")
	}
	for i, t := range o.Tags {
		if _, err := ulid.ParseStrict(t); err != nil {
			return fmt.Errorf("object: tag %q: %w", t, err)
		}
		if slices.Contains(o.Tags[:i], t) {
			return fmt.Errorf("object: tag %q listed twice", t)
		}
	}
	return nil
}

// Namespace scopes. Every scope but system takes an ID segment.
var namespaceScopes = map[string]bool{
	"project": true, "user": true, "app": true, "org": true, "session": true, "system": false,
}

var segmentRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@+-]*$`)

// ValidateNamespace checks a scope-rooted namespace: project/<id>/...,
// user/<id>/..., app/<id>/..., org/<id>/..., session/<id>/... or system/...
// Segments are non-empty, start with a letter or digit and use letters,
// digits and . _ : @ + - only.
func ValidateNamespace(ns string) error {
	if len(ns) > 512 {
		return errors.New("namespace longer than 512 bytes")
	}
	segs := strings.Split(ns, "/")
	needsID, ok := namespaceScopes[segs[0]]
	if !ok {
		return fmt.Errorf("namespace %q: scope must be one of project, user, app, org, session, system", ns)
	}
	if needsID && len(segs) < 2 {
		return fmt.Errorf("namespace %q: scope %s needs an id segment", ns, segs[0])
	}
	for _, s := range segs[1:] {
		if !segmentRE.MatchString(s) {
			return fmt.Errorf("namespace %q: invalid segment %q", ns, s)
		}
	}
	return nil
}
