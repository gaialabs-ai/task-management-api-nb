// Package notify emails assignees through SendGrid.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	sendGridURL = "https://api.sendgrid.com/v3/mail/send"

	maxTitleRunes     = 200
	maxErrorBodyBytes = 1024
	maxRetryAfter     = 30 * time.Second
)

// ErrInvalidInput is wrapped by errors returned for an invalid assignee or title.
var ErrInvalidInput = errors.New("notify: invalid input")

// ErrNotConfigured is returned when no API key is configured.
var ErrNotConfigured = errors.New("notify: SENDGRID_API_KEY is not configured")

// APIError describes a non-2xx response from SendGrid.
type APIError struct {
	StatusCode int
	Status     string
	Body       string        // truncated response body
	RetryAfter time.Duration // parsed Retry-After header, 0 if absent
	Attempts   int           // attempts made when this error was returned
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("sendgrid returned %s after %d attempt(s)", e.Status, e.Attempts)
	if e.Body != "" {
		msg += ": " + e.Body
	}
	return msg
}

// Retryable reports whether the status is one the client retries.
func (e *APIError) Retryable() bool { return retryableStatus(e.StatusCode) }

func retryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code >= 500
}

// Notifier sends task notifications through the SendGrid mail API. It is safe
// for concurrent use; its fields are immutable after construction.
type Notifier struct {
	apiKey      string
	from        string
	sandbox     bool
	client      *http.Client
	endpoint    string
	maxAttempts int
	baseBackoff time.Duration
	maxBackoff  time.Duration

	// sleep waits for d or ctx cancellation; replaceable in tests.
	sleep func(ctx context.Context, d time.Duration) error
}

// Option customises a Notifier.
type Option func(*Notifier)

// WithEndpoint overrides the SendGrid mail-send URL (e.g. an httptest server).
func WithEndpoint(url string) Option { return func(n *Notifier) { n.endpoint = url } }

// WithHTTPClient injects the HTTP client. A nil client is ignored.
func WithHTTPClient(c *http.Client) Option {
	return func(n *Notifier) {
		if c != nil {
			n.client = c
		}
	}
}

// WithSandbox enables or disables SendGrid sandbox mode in the payload.
func WithSandbox(on bool) Option { return func(n *Notifier) { n.sandbox = on } }

// WithRetry sets the maximum attempts (>=1) and backoff bounds.
func WithRetry(maxAttempts int, base, maxDelay time.Duration) Option {
	return func(n *Notifier) {
		if maxAttempts < 1 {
			maxAttempts = 1
		}
		n.maxAttempts, n.baseBackoff, n.maxBackoff = maxAttempts, base, maxDelay
	}
}

// New builds a Notifier from cfg and options.
func New(cfg Config, opts ...Option) *Notifier {
	n := &Notifier{
		apiKey:      cfg.APIKey,
		from:        cfg.From,
		client:      &http.Client{Timeout: cfg.Timeout},
		endpoint:    sendGridURL,
		maxAttempts: cfg.MaxAttempts,
		baseBackoff: cfg.BaseBackoff,
		maxBackoff:  cfg.MaxBackoff,
		sleep:       sleepCtx,
	}
	if n.maxAttempts < 1 {
		n.maxAttempts = 1
	}
	for _, o := range opts {
		o(n)
	}
	return n
}

// FromEnv builds a Notifier from the environment. It never panics: if the
// configuration is invalid it falls back to defaults (keeping the API key).
// Use LoadConfig + New to detect invalid configuration at startup.
func FromEnv() *Notifier {
	cfg, err := LoadConfig()
	if err != nil {
		key := cfg.APIKey
		cfg = DefaultConfig()
		cfg.APIKey = key
	}
	return New(cfg)
}

// Enabled reports whether an API key is configured.
func (n *Notifier) Enabled() bool {
	return n.apiKey != ""
}

// TaskAssigned emails the assignee that a task was assigned to them. Network
// errors, 429 and 5xx responses are retried with exponential backoff and
// jitter (honouring Retry-After); other 4xx responses are not retried.
func (n *Notifier) TaskAssigned(ctx context.Context, assignee, title string) error {
	assignee = strings.TrimSpace(assignee)
	if err := validateAssignee(assignee); err != nil {
		return err
	}
	if err := validateTitle(title); err != nil {
		return err
	}
	if n.apiKey == "" {
		return ErrNotConfigured
	}

	payload := map[string]any{
		"personalizations": []map[string]any{{"to": []map[string]string{{"email": assignee}}}},
		"from":             map[string]string{"email": n.from},
		"subject":          "Task assigned: " + title,
		"content":          []map[string]string{{"type": "text/plain", "value": fmt.Sprintf("You were assigned the task %q.", title)}},
		"mail_settings":    map[string]any{"sandbox_mode": map[string]bool{"enable": n.sandbox}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	var lastErr error
	for attempt := 1; attempt <= n.maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("notify: %w", err)
		}
		retryAfter, err := n.send(ctx, body, attempt)
		if err == nil {
			return nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return fmt.Errorf("notify: %w (last error: %v)", ctx.Err(), err)
		}
		var apiErr *APIError
		if errors.As(err, &apiErr) && !apiErr.Retryable() {
			return err
		}
		if attempt == n.maxAttempts {
			break
		}
		delay := n.backoff(attempt)
		if retryAfter > 0 {
			delay = retryAfter
		}
		if err := n.sleep(ctx, delay); err != nil {
			return fmt.Errorf("notify: %w (last error: %v)", err, lastErr)
		}
	}
	var apiErr *APIError
	if errors.As(lastErr, &apiErr) {
		return lastErr
	}
	return fmt.Errorf("notify: giving up after %d attempt(s): %w", n.maxAttempts, lastErr)
}

// send performs one attempt. On a non-2xx response it returns an *APIError and
// the parsed Retry-After delay.
func (n *Notifier) send(ctx context.Context, body []byte, attempt int) (time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+n.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err != nil {
		return 0, redactKey(err, n.apiKey)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBodyBytes))
		return 0, nil
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	ra := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
	return ra, &APIError{
		StatusCode: resp.StatusCode,
		Status:     resp.Status,
		Body:       strings.TrimSpace(string(b)),
		RetryAfter: ra,
		Attempts:   attempt,
	}
}

// redactKey guards against the key ever leaking through a transport error.
func redactKey(err error, key string) error {
	if key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, redacted))
}

// backoff returns the jittered delay before retry number attempt (1-based):
// base*2^(attempt-1) capped at max, then randomised into [d/2, d].
func (n *Notifier) backoff(attempt int) time.Duration {
	if n.baseBackoff <= 0 || n.maxBackoff <= 0 {
		return 0
	}
	d := n.baseBackoff
	for i := 1; i < attempt && d < n.maxBackoff; i++ {
		d *= 2
	}
	if d > n.maxBackoff {
		d = n.maxBackoff
	}
	half := d / 2
	return half + time.Duration(rand.Int64N(int64(d-half)+1))
}

// parseRetryAfter parses delta-seconds or an HTTP date; result is capped.
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	var d time.Duration
	if secs, err := strconv.Atoi(v); err == nil {
		if secs <= 0 {
			return 0
		}
		if secs > int(maxRetryAfter/time.Second) {
			return maxRetryAfter
		}
		d = time.Duration(secs) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		d = t.Sub(now)
	}
	if d <= 0 {
		return 0
	}
	if d > maxRetryAfter {
		d = maxRetryAfter
	}
	return d
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func validateAssignee(email string) error {
	if email == "" {
		return fmt.Errorf("%w: assignee email is empty", ErrInvalidInput)
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || !strings.Contains(email[strings.LastIndex(email, "@"):], ".") {
		return fmt.Errorf("%w: assignee %q is not a valid email address", ErrInvalidInput, email)
	}
	return nil
}

func validateTitle(title string) error {
	if strings.TrimSpace(title) == "" {
		return fmt.Errorf("%w: title is empty", ErrInvalidInput)
	}
	if utf8.RuneCountInString(title) > maxTitleRunes {
		return fmt.Errorf("%w: title exceeds %d characters", ErrInvalidInput, maxTitleRunes)
	}
	for _, r := range title {
		if unicode.IsControl(r) {
			return fmt.Errorf("%w: title contains control characters", ErrInvalidInput)
		}
	}
	return nil
}
