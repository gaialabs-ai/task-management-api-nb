package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testKey = "SG.super-secret-test-key"

// newTestNotifier builds a Notifier pointed at url with zero-delay backoff.
func newTestNotifier(url string, attempts int, opts ...Option) *Notifier {
	cfg := DefaultConfig()
	cfg.APIKey = testKey
	all := append([]Option{WithEndpoint(url), WithRetry(attempts, 0, 0)}, opts...)
	return New(cfg, all...)
}

func TestTaskAssignedSuccessAndPayload(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			var gotAuth, gotCT, gotMethod string
			var payload map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotAuth, gotCT, gotMethod = r.Header.Get("Authorization"), r.Header.Get("Content-Type"), r.Method
				_ = json.NewDecoder(r.Body).Decode(&payload)
				w.WriteHeader(http.StatusAccepted)
			}))
			defer srv.Close()

			n := newTestNotifier(srv.URL, 3, WithSandbox(sandbox))
			if err := n.TaskAssigned(context.Background(), "bob@example.com", "Write tests"); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotMethod != http.MethodPost || gotAuth != "Bearer "+testKey || gotCT != "application/json" {
				t.Errorf("bad request: %s auth=%q ct=%q", gotMethod, gotAuth, gotCT)
			}
			if payload["subject"] != "Task assigned: Write tests" {
				t.Errorf("subject = %v", payload["subject"])
			}
			to := payload["personalizations"].([]any)[0].(map[string]any)["to"].([]any)[0].(map[string]any)["email"]
			if to != "bob@example.com" {
				t.Errorf("to = %v", to)
			}
			if from := payload["from"].(map[string]any)["email"]; from != DefaultFrom {
				t.Errorf("from = %v", from)
			}
			if c := payload["content"].([]any)[0].(map[string]any); c["type"] != "text/plain" || !strings.Contains(c["value"].(string), "Write tests") {
				t.Errorf("content = %v", c)
			}
			sb := payload["mail_settings"].(map[string]any)["sandbox_mode"].(map[string]any)["enable"]
			if sb != sandbox {
				t.Errorf("sandbox_mode.enable = %v, want %v", sb, sandbox)
			}
		})
	}
}

func TestClientErrorNotRetried(t *testing.T) {
	for _, code := range []int{400, 401, 403, 404} {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(code)
			_, _ = io.WriteString(w, `{"errors":[{"message":"nope"}]}`)
		}))
		n := newTestNotifier(srv.URL, 5)
		err := n.TaskAssigned(context.Background(), "a@example.com", "t")
		srv.Close()
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != code {
			t.Fatalf("code %d: err = %v", code, err)
		}
		if apiErr.Retryable() || apiErr.Attempts != 1 || !strings.Contains(apiErr.Body, "nope") {
			t.Errorf("code %d: unexpected APIError %+v", code, apiErr)
		}
		if calls.Load() != 1 {
			t.Errorf("code %d: calls = %d, want 1", code, calls.Load())
		}
	}
}

func TestRetryThenSuccess(t *testing.T) {
	for _, code := range []int{429, 500, 502, 503} {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) < 3 {
				w.WriteHeader(code)
				return
			}
			w.WriteHeader(http.StatusAccepted)
		}))
		n := newTestNotifier(srv.URL, 3)
		err := n.TaskAssigned(context.Background(), "a@example.com", "t")
		srv.Close()
		if err != nil {
			t.Fatalf("code %d: %v", code, err)
		}
		if calls.Load() != 3 {
			t.Errorf("code %d: calls = %d, want 3", code, calls.Load())
		}
	}
}

func TestRetryExhaustion(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	n := newTestNotifier(srv.URL, 4)
	err := n.TaskAssigned(context.Background(), "a@example.com", "t")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 503 || apiErr.Attempts != 4 {
		t.Fatalf("err = %v (%+v)", err, apiErr)
	}
	if calls.Load() != 4 {
		t.Errorf("calls = %d, want 4", calls.Load())
	}
}

func TestNetworkErrorRetried(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // connection refused from now on
	var sleeps atomic.Int32
	n := newTestNotifier(url, 3)
	n.sleep = func(ctx context.Context, d time.Duration) error { sleeps.Add(1); return nil }
	err := n.TaskAssigned(context.Background(), "a@example.com", "t")
	if err == nil {
		t.Fatal("expected error")
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		t.Errorf("network error should not be an APIError: %v", err)
	}
	if sleeps.Load() != 2 {
		t.Errorf("sleeps = %d, want 2 (retries between 3 attempts)", sleeps.Load())
	}
}

func TestRetryAfterHonored(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	var slept []time.Duration
	n := newTestNotifier(srv.URL, 3)
	n.sleep = func(ctx context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	if err := n.TaskAssigned(context.Background(), "a@example.com", "t"); err != nil {
		t.Fatal(err)
	}
	if len(slept) != 1 || slept[0] != 2*time.Second {
		t.Errorf("slept = %v, want [2s]", slept)
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := map[string]time.Duration{
		"":                     0,
		"abc":                  0,
		"-5":                   0,
		"3":                    3 * time.Second,
		"3600":                 maxRetryAfter,
		now.Add(5 * time.Second).Format(http.TimeFormat): 5 * time.Second,
		now.Add(-time.Hour).Format(http.TimeFormat):      0,
	}
	for in, want := range cases {
		if got := parseRetryAfter(in, now); got != want {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestBackoffBounds(t *testing.T) {
	n := New(Config{APIKey: testKey, From: DefaultFrom, MaxAttempts: 5},
		WithRetry(5, 100*time.Millisecond, 400*time.Millisecond))
	for attempt := 1; attempt <= 8; attempt++ {
		for i := 0; i < 50; i++ {
			d := n.backoff(attempt)
			if d < 0 || d > 400*time.Millisecond {
				t.Fatalf("attempt %d: backoff %v out of bounds", attempt, d)
			}
		}
	}
	if d := n.backoff(1); d < 50*time.Millisecond || d > 100*time.Millisecond {
		t.Errorf("attempt 1 backoff %v not in [50ms,100ms]", d)
	}
}

func TestContextCancelStopsRetries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	n := newTestNotifier(srv.URL, 5)
	n.sleep = func(ctx context.Context, d time.Duration) error { cancel(); return ctx.Err() }
	err := n.TaskAssigned(ctx, "a@example.com", "t")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
}

func TestAlreadyCancelledContext(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := newTestNotifier(srv.URL, 3).TaskAssigned(ctx, "a@example.com", "t")
	if !errors.Is(err, context.Canceled) || calls.Load() != 0 {
		t.Fatalf("err = %v calls = %d", err, calls.Load())
	}
}

func TestRealSleepHonorsContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := sleepCtx(ctx, time.Minute); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Error("sleepCtx did not return promptly")
	}
}

func TestInvalidInput(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer srv.Close()
	n := newTestNotifier(srv.URL, 3)
	cases := []struct{ name, assignee, title string }{
		{"empty assignee", "", "t"},
		{"no at sign", "bob", "t"},
		{"display name", "Bob <bob@example.com>", "t"},
		{"no domain dot", "bob@localhost", "t"},
		{"empty title", "bob@example.com", "   "},
		{"newline title", "bob@example.com", "a\nb"},
		{"long title", "bob@example.com", strings.Repeat("x", maxTitleRunes+1)},
	}
	for _, c := range cases {
		err := n.TaskAssigned(context.Background(), c.assignee, c.title)
		if !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: err = %v, want ErrInvalidInput", c.name, err)
		}
	}
	if calls.Load() != 0 {
		t.Errorf("server was called %d times for invalid input", calls.Load())
	}
}

func TestNotConfigured(t *testing.T) {
	n := New(DefaultConfig())
	if n.Enabled() {
		t.Error("Enabled() should be false without key")
	}
	if err := n.TaskAssigned(context.Background(), "a@example.com", "t"); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("err = %v", err)
	}
}

func TestInjectedHTTPClient(t *testing.T) {
	var used atomic.Bool
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		used.Store(true)
		return &http.Response{StatusCode: 202, Status: "202 Accepted", Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	})
	n := newTestNotifier("http://example.invalid/mail", 1, WithHTTPClient(&http.Client{Transport: rt}))
	if err := n.TaskAssigned(context.Background(), "a@example.com", "t"); err != nil || !used.Load() {
		t.Fatalf("err=%v used=%v", err, used.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTransportErrorRedactsKey(t *testing.T) {
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("boom " + testKey)
	})
	n := newTestNotifier("http://example.invalid", 1, WithHTTPClient(&http.Client{Transport: rt}))
	err := n.TaskAssigned(context.Background(), "a@example.com", "t")
	if err == nil || strings.Contains(err.Error(), testKey) {
		t.Fatalf("err = %v", err)
	}
}

func TestConcurrentUse(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1)%3 == 0 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	n := newTestNotifier(srv.URL, 4)
	var wg sync.WaitGroup
	errs := make(chan error, 50)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- n.TaskAssigned(context.Background(), fmt.Sprintf("u%d@example.com", i), fmt.Sprintf("task %d", i))
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	}
}

func TestFromEnvNoKeyDoesNotPanic(t *testing.T) {
	t.Setenv(EnvAPIKey, "")
	t.Setenv(EnvMaxAttempts, "not-a-number")
	n := FromEnv()
	if n == nil || n.Enabled() {
		t.Fatalf("n = %+v", n)
	}
}

func TestFromEnvKeepsKeyOnBadSettings(t *testing.T) {
	t.Setenv(EnvAPIKey, testKey)
	t.Setenv(EnvTimeout, "garbage")
	if n := FromEnv(); !n.Enabled() {
		t.Error("key should be kept when other settings are invalid")
	}
}
