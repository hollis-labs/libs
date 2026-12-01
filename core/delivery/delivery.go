package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Destination is one place a payload can be delivered to. Kind selects the
// executor; Config is that executor's JSON config. Name labels the
// destination in errors and receipts.
type Destination struct {
	Name   string          `json:"name,omitempty"`
	Kind   string          `json:"kind"`
	Config json.RawMessage `json:"config,omitempty"`
}

// Subject names what a payload is about by an opaque id and revision. The
// package never interprets either value.
type Subject struct {
	ID       string `json:"id"`
	Revision string `json:"revision,omitempty"`
}

// Payload is what gets delivered: bytes with a media type, string metadata
// and the subject they belong to.
type Payload struct {
	Subject   Subject           `json:"subject"`
	MediaType string            `json:"media_type,omitempty"`
	Body      []byte            `json:"body,omitempty"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

// Receipt records one successful delivery of a subject to a destination.
// Ref is the executor's reference for what it wrote or called (a file path,
// a request line, a command's output).
type Receipt struct {
	Subject     Subject   `json:"subject"`
	Destination string    `json:"destination,omitempty"`
	Kind        string    `json:"kind"`
	Ref         string    `json:"ref"`
	Attempts    int       `json:"attempts"`
	DeliveredAt time.Time `json:"delivered_at"`
}

// ProbeResult reports whether a destination looks usable.
type ProbeResult struct {
	Reachable bool   `json:"reachable"`
	Message   string `json:"message"`
}

// RetryPolicy is how often, and how far apart, a retryable failure is tried
// again.
type RetryPolicy struct {
	MaxAttempts int `json:"max_attempts"`
	BackoffMS   int `json:"backoff_ms"`
}

// Executor delivers payloads for one destination kind.
type Executor interface {
	// Execute makes one delivery attempt and returns its reference. Mark an
	// error with Retryable when trying again may succeed.
	Execute(ctx context.Context, destination Destination, payload Payload) (ref string, err error)
	// Probe checks the destination without delivering anything.
	Probe(ctx context.Context, destination Destination) (ProbeResult, error)
	// DefaultRetry is the retry policy used where the config sets none.
	DefaultRetry() RetryPolicy
}

// ErrUnsupportedKind is returned for a destination kind no executor is
// registered for.
var ErrUnsupportedKind = errors.New("unsupported destination kind")

// Registry binds destination kinds to executors. It is safe for concurrent
// use.
type Registry struct {
	mu        sync.RWMutex
	executors map[string]Executor
	now       func() time.Time
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{executors: map[string]Executor{}, now: time.Now}
}

// NewDefaultRegistry returns a registry with the built-in kinds bound:
// "file", "api", "cli" and "callback". baseDir anchors relative paths in file
// and cli configs; empty means the process working directory.
func NewDefaultRegistry(baseDir string) *Registry {
	r := NewRegistry()
	_ = r.Register(KindFile, FileExecutor{BaseDir: baseDir})
	_ = r.Register(KindAPI, APIExecutor{})
	_ = r.Register(KindCLI, CLIExecutor{BaseDir: baseDir})
	_ = r.Register(KindCallback, CallbackExecutor{})
	return r
}

// Register binds kind to e. Binding a kind twice is an error.
func (r *Registry) Register(kind string, e Executor) error {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		return errors.New("register executor: empty kind")
	}
	if e == nil {
		return fmt.Errorf("register executor %q: nil executor", kind)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.executors[kind]; ok {
		return fmt.Errorf("register executor %q: kind already registered", kind)
	}
	r.executors[kind] = e
	return nil
}

// Executor returns the executor bound to kind.
func (r *Registry) Executor(kind string) (Executor, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.executors[kind]
	return e, ok
}

// Kinds lists the bound kinds, sorted.
func (r *Registry) Kinds() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.executors))
	for k := range r.executors {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (r *Registry) executor(kind string) (Executor, error) {
	e, ok := r.Executor(kind)
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrUnsupportedKind, kind)
	}
	return e, nil
}

// Deliver delivers payload to destination, retrying retryable failures by the
// destination's retry policy. On failure the error names the attempt count.
func (r *Registry) Deliver(ctx context.Context, destination Destination, payload Payload) (Receipt, error) {
	e, err := r.executor(destination.Kind)
	if err != nil {
		return Receipt{}, err
	}
	retry := RetryFor(destination, e.DefaultRetry())
	attempts := 0
	var lastErr error
	for {
		attempts++
		ref, err := e.Execute(ctx, destination, payload)
		if err == nil {
			return r.receipt(destination, payload, ref, attempts), nil
		}
		lastErr = err
		if attempts >= retry.MaxAttempts || !IsRetryable(err) {
			break
		}
		if retry.BackoffMS > 0 {
			timer := time.NewTimer(Backoff(retry, attempts))
			select {
			case <-ctx.Done():
				timer.Stop()
				return Receipt{Attempts: attempts}, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return Receipt{Attempts: attempts}, &AttemptsError{Attempts: attempts, Err: lastErr}
}

// MaxBackoff caps the wait between two attempts.
const MaxBackoff = time.Minute

// Backoff is the wait after the given failed attempt (1-based): BackoffMS,
// doubling with each further attempt, capped at MaxBackoff.
func Backoff(p RetryPolicy, attempt int) time.Duration {
	d := time.Duration(p.BackoffMS) * time.Millisecond
	if d <= 0 {
		return 0
	}
	for i := 1; i < attempt && d < MaxBackoff; i++ {
		d *= 2
	}
	return min(d, MaxBackoff)
}

// DeliverOnce makes a single attempt, ignoring the retry policy.
func (r *Registry) DeliverOnce(ctx context.Context, destination Destination, payload Payload) (Receipt, error) {
	e, err := r.executor(destination.Kind)
	if err != nil {
		return Receipt{}, err
	}
	ref, err := e.Execute(ctx, destination, payload)
	if err != nil {
		return Receipt{Attempts: 1}, err
	}
	return r.receipt(destination, payload, ref, 1), nil
}

// Probe checks destination with its kind's executor.
func (r *Registry) Probe(ctx context.Context, destination Destination) (ProbeResult, error) {
	e, err := r.executor(destination.Kind)
	if err != nil {
		return ProbeResult{}, err
	}
	return e.Probe(ctx, destination)
}

// EffectiveRetry is the retry policy Deliver would use for destination.
func (r *Registry) EffectiveRetry(destination Destination) (RetryPolicy, error) {
	e, err := r.executor(destination.Kind)
	if err != nil {
		return RetryPolicy{}, err
	}
	return RetryFor(destination, e.DefaultRetry()), nil
}

func (r *Registry) receipt(destination Destination, payload Payload, ref string, attempts int) Receipt {
	return Receipt{
		Subject:     payload.Subject,
		Destination: destination.Name,
		Kind:        destination.Kind,
		Ref:         ref,
		Attempts:    attempts,
		DeliveredAt: r.now().UTC(),
	}
}

var defaultRegistry = NewDefaultRegistry("")

// Deliver delivers payload with the built-in executors (see
// NewDefaultRegistry). Use a Registry to add kinds or anchor relative paths.
func Deliver(ctx context.Context, destination Destination, payload Payload) (Receipt, error) {
	return defaultRegistry.Deliver(ctx, destination, payload)
}

// Probe checks destination with the built-in executors.
func Probe(ctx context.Context, destination Destination) (ProbeResult, error) {
	return defaultRegistry.Probe(ctx, destination)
}

// RetryFor reads destination's "retry" config and fills unset values from
// def: MaxAttempts <= 0 takes def.MaxAttempts (at least 1); a negative backoff
// becomes 0; a zero backoff takes def.BackoffMS when more than one attempt is
// allowed.
func RetryFor(destination Destination, def RetryPolicy) RetryPolicy {
	var cfg struct {
		Retry RetryPolicy `json:"retry"`
	}
	if len(destination.Config) > 0 {
		if err := json.Unmarshal(destination.Config, &cfg); err != nil {
			return RetryPolicy{MaxAttempts: 1}
		}
	}
	out := cfg.Retry
	if out.MaxAttempts <= 0 {
		out.MaxAttempts = max(def.MaxAttempts, 1)
	}
	if out.BackoffMS < 0 {
		out.BackoffMS = 0
	}
	if out.BackoffMS == 0 && def.BackoffMS > 0 && out.MaxAttempts > 1 {
		out.BackoffMS = def.BackoffMS
	}
	return out
}

// DecodeConfig decodes destination's config into T. An empty config yields
// T's zero value.
func DecodeConfig[T any](destination Destination) (T, error) {
	var out T
	if len(destination.Config) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(destination.Config, &out); err != nil {
		return out, fmt.Errorf("decode destination config: %w", err)
	}
	return out, nil
}
