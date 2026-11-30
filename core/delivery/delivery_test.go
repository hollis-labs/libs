package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDeliver_APIEventuallySucceeds(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n < 3 {
			http.Error(w, "temporary", http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	destination := dest("messaging-api", KindAPI, fmt.Sprintf(`{
		"base_url": %q,
		"path": "/api/messaging/send",
		"retry": {"max_attempts": 3, "backoff_ms": 1},
		"body": {"Subject": "{{.Metadata.title}}", "Body": "{{.Body}}"}
	}`, srv.URL))

	receipt, err := Deliver(context.Background(), destination, testPayload())
	if err != nil {
		t.Fatalf("deliver with retry: %v", err)
	}
	if receipt.Attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", receipt.Attempts)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected 3 http calls, got %d", calls.Load())
	}
}

// Callback destinations use the same retry mechanism as every other kind.
func TestDeliver_CallbackEventuallySucceeds(t *testing.T) {
	var calls atomic.Int32
	var lastGenerator atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		lastGenerator.Store(body["generator"])
		if n < 3 {
			http.Error(w, "temporary", http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	destination := dest("wake", KindCallback, fmt.Sprintf(`{
		"target": %q,
		"generator": "wiki_page",
		"retry": {"max_attempts": 3, "backoff_ms": 1}
	}`, srv.URL))

	receipt, err := Deliver(context.Background(), destination, testPayload())
	if err != nil {
		t.Fatalf("deliver callback with retry: %v", err)
	}
	if receipt.Attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", receipt.Attempts)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected 3 http calls, got %d", calls.Load())
	}
	if lastGenerator.Load() != "wiki_page" {
		t.Fatalf("expected generator forwarded unmodified on final attempt, got %#v", lastGenerator.Load())
	}
}

func TestRetryFor_CallbackDecodesAndDefaults(t *testing.T) {
	r := NewDefaultRegistry("")
	got, err := r.EffectiveRetry(dest("", KindCallback, `{"target":"https://wake.example.com/wake","generator":"wiki_page","retry":{"max_attempts":7,"backoff_ms":250}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxAttempts != 7 || got.BackoffMS != 250 {
		t.Fatalf("expected decoded callback retry config, got %+v", got)
	}
	got, err = r.EffectiveRetry(dest("", KindCallback, `{"target":"https://wake.example.com/wake","generator":"wiki_page"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxAttempts != 3 || got.BackoffMS != 500 {
		t.Fatalf("expected callback retry defaults (3 attempts, 500ms), got %+v", got)
	}
}

func TestRetryFor_FileDefaultsToOneAttempt(t *testing.T) {
	got, err := NewDefaultRegistry("").EffectiveRetry(dest("", KindFile, `{"root":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxAttempts != 1 || got.BackoffMS != 0 {
		t.Fatalf("expected file retry defaults (1 attempt, 0ms), got %+v", got)
	}
	got = RetryFor(dest("", "x", `{"retry":{"max_attempts":2,"backoff_ms":-5}}`), RetryPolicy{MaxAttempts: 1})
	if got.MaxAttempts != 2 || got.BackoffMS != 0 {
		t.Fatalf("negative backoff should clamp to 0, got %+v", got)
	}
}

type fakeExecutor struct {
	calls atomic.Int32
	errs  []error
	retry RetryPolicy
}

func (f *fakeExecutor) Execute(context.Context, Destination, Payload) (string, error) {
	n := int(f.calls.Add(1))
	if n <= len(f.errs) && f.errs[n-1] != nil {
		return "", f.errs[n-1]
	}
	return fmt.Sprintf("fake:%d", n), nil
}
func (f *fakeExecutor) Probe(context.Context, Destination) (ProbeResult, error) {
	return ProbeResult{Reachable: true, Message: "fake_ready"}, nil
}
func (f *fakeExecutor) DefaultRetry() RetryPolicy { return f.retry }

func TestRegistry_ReceiptNamesSubjectAndDestination(t *testing.T) {
	r := NewRegistry()
	fixed := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return fixed }
	if err := r.Register("fake", &fakeExecutor{retry: RetryPolicy{MaxAttempts: 1}}); err != nil {
		t.Fatal(err)
	}
	receipt, err := r.Deliver(context.Background(), Destination{Name: "f1", Kind: "fake"}, testPayload())
	if err != nil {
		t.Fatal(err)
	}
	want := Receipt{Subject: Subject{ID: "item-123", Revision: "3"}, Destination: "f1", Kind: "fake", Ref: "fake:1", Attempts: 1, DeliveredAt: fixed}
	if receipt != want {
		t.Fatalf("receipt = %+v, want %+v", receipt, want)
	}
}

func TestRegistry_NonRetryableStopsAfterOneAttempt(t *testing.T) {
	r := NewRegistry()
	f := &fakeExecutor{errs: []error{errors.New("bad request")}, retry: RetryPolicy{MaxAttempts: 5, BackoffMS: 1}}
	_ = r.Register("fake", f)
	receipt, err := r.Deliver(context.Background(), Destination{Kind: "fake"}, testPayload())
	if err == nil || !strings.Contains(err.Error(), "attempts=1: bad request") {
		t.Fatalf("expected attempts=1 error, got %v", err)
	}
	var ae *AttemptsError
	if !errors.As(err, &ae) || ae.Attempts != 1 || receipt.Attempts != 1 {
		t.Fatalf("expected AttemptsError with 1 attempt, got %v / %+v", err, receipt)
	}
	if f.calls.Load() != 1 {
		t.Fatalf("expected one call, got %d", f.calls.Load())
	}
}

func TestRegistry_RetryableExhaustsAttempts(t *testing.T) {
	r := NewRegistry()
	boom := Retryable(errors.New("down"))
	f := &fakeExecutor{errs: []error{boom, boom, boom}, retry: RetryPolicy{MaxAttempts: 3}}
	_ = r.Register("fake", f)
	_, err := r.Deliver(context.Background(), Destination{Kind: "fake"}, testPayload())
	if err == nil || !strings.Contains(err.Error(), "attempts=3") || !IsRetryable(err) {
		t.Fatalf("expected retryable attempts=3 error, got %v", err)
	}
}

func TestRegistry_ContextCancelDuringBackoff(t *testing.T) {
	r := NewRegistry()
	boom := Retryable(errors.New("down"))
	_ = r.Register("fake", &fakeExecutor{errs: []error{boom, boom}, retry: RetryPolicy{MaxAttempts: 2, BackoffMS: 60_000}})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := r.Deliver(ctx, Destination{Kind: "fake"}, testPayload())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context deadline, got %v", err)
	}
}

func TestRegistry_UnsupportedKindAndDuplicateRegister(t *testing.T) {
	r := NewDefaultRegistry("")
	if _, err := r.Deliver(context.Background(), Destination{Kind: "mcp"}, testPayload()); !errors.Is(err, ErrUnsupportedKind) {
		t.Fatalf("expected ErrUnsupportedKind, got %v", err)
	}
	if _, err := r.Probe(context.Background(), Destination{Kind: "nope"}); !errors.Is(err, ErrUnsupportedKind) {
		t.Fatalf("expected ErrUnsupportedKind from probe, got %v", err)
	}
	if err := r.Register(KindFile, FileExecutor{}); err == nil {
		t.Fatal("expected duplicate register to fail")
	}
	if err := r.Register("mcp", &fakeExecutor{}); err != nil {
		t.Fatalf("registering a new kind: %v", err)
	}
	if got := strings.Join(r.Kinds(), ","); got != "api,callback,cli,file,mcp" {
		t.Fatalf("kinds = %s", got)
	}
}

func TestRegistry_DeliverOnceIgnoresRetry(t *testing.T) {
	r := NewRegistry()
	f := &fakeExecutor{errs: []error{Retryable(errors.New("down"))}, retry: RetryPolicy{MaxAttempts: 3}}
	_ = r.Register("fake", f)
	if _, err := r.DeliverOnce(context.Background(), Destination{Kind: "fake"}, testPayload()); err == nil {
		t.Fatal("expected error")
	}
	if f.calls.Load() != 1 {
		t.Fatalf("expected one call, got %d", f.calls.Load())
	}
}
