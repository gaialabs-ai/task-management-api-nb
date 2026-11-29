package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

type call struct{ assignee, title string }

// fakeNotifier records calls; block (if set) holds each send until closed or ctx ends.
type fakeNotifier struct {
	enabled bool
	err     error
	block   chan struct{}

	mu    sync.Mutex
	calls []call
	got   chan call
}

func newFake() *fakeNotifier { return &fakeNotifier{enabled: true, got: make(chan call, 16)} }

func (f *fakeNotifier) Enabled() bool { return f.enabled }

func (f *fakeNotifier) TaskAssigned(ctx context.Context, assignee, title string) error {
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c := call{assignee, title}
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	f.got <- c
	return f.err
}

func (f *fakeNotifier) snapshot() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]call(nil), f.calls...)
}

func setup(t *testing.T, n Notifier) (*Handler, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := NewHandler(services.NewTaskService(), WithNotifier(n), WithNotifyTimeout(5*time.Second))
	r := gin.New()
	h.RegisterRoutes(r)
	return h, r
}

func do(t *testing.T, r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func waitCall(t *testing.T, f *fakeNotifier) call {
	t.Helper()
	select {
	case c := <-f.got:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for notification")
		return call{}
	}
}

func shutdown(t *testing.T, h *Handler) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

func TestCreateWithAssigneeNotifies(t *testing.T) {
	f := newFake()
	h, r := setup(t, f)
	w := do(t, r, http.MethodPost, "/api/v1/tasks", map[string]any{"title": "Ship it", "assigned_to": "bob@example.com"})
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if c := waitCall(t, f); c != (call{"bob@example.com", "Ship it"}) {
		t.Errorf("call = %+v", c)
	}
	shutdown(t, h)
}

func TestCreateWithoutAssigneeDoesNotNotify(t *testing.T) {
	f := newFake()
	h, r := setup(t, f)
	if w := do(t, r, http.MethodPost, "/api/v1/tasks", map[string]any{"title": "Solo"}); w.Code != http.StatusCreated {
		t.Fatalf("status = %d", w.Code)
	}
	shutdown(t, h)
	if n := len(f.snapshot()); n != 0 {
		t.Errorf("calls = %d, want 0", n)
	}
}

func TestUpdateAssignNotifies(t *testing.T) {
	f := newFake()
	h, r := setup(t, f)
	w := do(t, r, http.MethodPost, "/api/v1/tasks", map[string]any{"title": "Later"})
	var task struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &task)

	// Update without assignee: no notification.
	if w := do(t, r, http.MethodPut, "/api/v1/tasks/"+task.ID, map[string]any{"description": "d"}); w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	// Update with assignee: notification.
	if w := do(t, r, http.MethodPut, "/api/v1/tasks/"+task.ID, map[string]any{"assigned_to": "amy@example.com"}); w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if c := waitCall(t, f); c != (call{"amy@example.com", "Later"}) {
		t.Errorf("call = %+v", c)
	}
	shutdown(t, h)
	if n := len(f.snapshot()); n != 1 {
		t.Errorf("calls = %d, want 1", n)
	}
}

func TestNotifierFailureDoesNotFailRequest(t *testing.T) {
	f := newFake()
	f.err = errors.New("sendgrid down")
	h, r := setup(t, f)
	w := do(t, r, http.MethodPost, "/api/v1/tasks", map[string]any{"title": "x", "assigned_to": "bob@example.com"})
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d", w.Code)
	}
	waitCall(t, f)
	shutdown(t, h)
}

func TestDisabledNotifierSkips(t *testing.T) {
	f := newFake()
	f.enabled = false
	h, r := setup(t, f)
	if w := do(t, r, http.MethodPost, "/api/v1/tasks", map[string]any{"title": "x", "assigned_to": "bob@example.com"}); w.Code != http.StatusCreated {
		t.Fatalf("status = %d", w.Code)
	}
	shutdown(t, h)
	if n := len(f.snapshot()); n != 0 {
		t.Errorf("calls = %d, want 0", n)
	}
}

func TestDefaultHandlerWithoutNotifier(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHandler(services.NewTaskService())
	r := gin.New()
	h.RegisterRoutes(r)
	if w := do(t, r, http.MethodPost, "/api/v1/tasks", map[string]any{"title": "x", "assigned_to": "bob@example.com"}); w.Code != http.StatusCreated {
		t.Fatalf("status = %d", w.Code)
	}
	shutdown(t, h)
}

func TestShutdownDrainsInFlight(t *testing.T) {
	f := newFake()
	f.block = make(chan struct{})
	h, r := setup(t, f)
	if w := do(t, r, http.MethodPost, "/api/v1/tasks", map[string]any{"title": "slow", "assigned_to": "bob@example.com"}); w.Code != http.StatusCreated {
		t.Fatalf("status = %d", w.Code)
	}
	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		done <- h.Shutdown(ctx)
	}()
	select {
	case err := <-done:
		t.Fatalf("Shutdown returned before send finished: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(f.block)
	if err := <-done; err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if n := len(f.snapshot()); n != 1 {
		t.Errorf("calls = %d, want 1 (send completed before drain returned)", n)
	}
}

func TestShutdownTimeoutCancelsSends(t *testing.T) {
	f := newFake()
	f.block = make(chan struct{}) // never closed
	h, r := setup(t, f)
	do(t, r, http.MethodPost, "/api/v1/tasks", map[string]any{"title": "stuck", "assigned_to": "bob@example.com"})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := h.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
}

func TestNoNotificationsAfterShutdown(t *testing.T) {
	f := newFake()
	h, r := setup(t, f)
	shutdown(t, h)
	if w := do(t, r, http.MethodPost, "/api/v1/tasks", map[string]any{"title": "late", "assigned_to": "bob@example.com"}); w.Code != http.StatusCreated {
		t.Fatalf("status = %d", w.Code)
	}
	if n := len(f.snapshot()); n != 0 {
		t.Errorf("calls = %d, want 0", n)
	}
}

func TestSendNotTiedToRequestContext(t *testing.T) {
	var sawCtxErr error
	done := make(chan struct{})
	n := &ctxProbe{fn: func(ctx context.Context) {
		time.Sleep(20 * time.Millisecond)
		sawCtxErr = ctx.Err()
		close(done)
	}}
	h, r := setup(t, n)
	b, _ := json.Marshal(map[string]any{"title": "x", "assigned_to": "bob@example.com"})
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", bytes.NewReader(b)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(httptest.NewRecorder(), req)
	cancel() // request context cancelled right after the response
	<-done
	if sawCtxErr != nil {
		t.Errorf("send context was cancelled with the request: %v", sawCtxErr)
	}
	shutdown(t, h)
}

type ctxProbe struct{ fn func(context.Context) }

func (p *ctxProbe) Enabled() bool { return true }
func (p *ctxProbe) TaskAssigned(ctx context.Context, _, _ string) error {
	p.fn(ctx)
	return nil
}
