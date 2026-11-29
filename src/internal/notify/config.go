package notify

import (
	"errors"
	"fmt"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"time"
)

// Environment variable names read by LoadConfig.
const (
	EnvAPIKey      = "SENDGRID_API_KEY"
	EnvFrom        = "NOTIFY_FROM"
	EnvMaxAttempts = "NOTIFY_MAX_ATTEMPTS"
	EnvTimeout     = "NOTIFY_TIMEOUT"
	EnvBaseBackoff = "NOTIFY_BASE_BACKOFF"
	EnvMaxBackoff  = "NOTIFY_MAX_BACKOFF"
)

// Defaults applied when the corresponding variable is unset.
const (
	DefaultFrom        = "tasks@gaialabs.ai"
	DefaultMaxAttempts = 3
	DefaultTimeout     = 10 * time.Second
	DefaultBaseBackoff = 500 * time.Millisecond
	DefaultMaxBackoff  = 8 * time.Second

	maxAllowedAttempts = 10
	redacted           = "[REDACTED]"
)

// Config holds notifier settings. The API key is never rendered by String,
// GoString, Format (any fmt verb) or structured logging.
type Config struct {
	APIKey      string        // SENDGRID_API_KEY; empty disables notifications
	From        string        // NOTIFY_FROM
	MaxAttempts int           // NOTIFY_MAX_ATTEMPTS: total tries per notification (1 = no retry)
	Timeout     time.Duration // NOTIFY_TIMEOUT: per-attempt HTTP timeout
	BaseBackoff time.Duration // NOTIFY_BASE_BACKOFF: first retry delay before jitter
	MaxBackoff  time.Duration // NOTIFY_MAX_BACKOFF: upper bound for a retry delay
}

// DefaultConfig returns a Config with default settings and no API key.
func DefaultConfig() Config {
	return Config{
		From:        DefaultFrom,
		MaxAttempts: DefaultMaxAttempts,
		Timeout:     DefaultTimeout,
		BaseBackoff: DefaultBaseBackoff,
		MaxBackoff:  DefaultMaxBackoff,
	}
}

// LoadConfig reads and validates configuration from the environment. A missing
// API key is not an error (notifications are simply disabled). Error messages
// never contain the API key.
func LoadConfig() (Config, error) {
	cfg := DefaultConfig()
	cfg.APIKey = strings.TrimSpace(os.Getenv(EnvAPIKey))
	if v := strings.TrimSpace(os.Getenv(EnvFrom)); v != "" {
		cfg.From = v
	}

	var errs []error
	if v := strings.TrimSpace(os.Getenv(EnvMaxAttempts)); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %q is not an integer", EnvMaxAttempts, v))
		} else {
			cfg.MaxAttempts = n
		}
	}
	for _, d := range []struct {
		name string
		dst  *time.Duration
	}{
		{EnvTimeout, &cfg.Timeout},
		{EnvBaseBackoff, &cfg.BaseBackoff},
		{EnvMaxBackoff, &cfg.MaxBackoff},
	} {
		if v := strings.TrimSpace(os.Getenv(d.name)); v != "" {
			parsed, err := time.ParseDuration(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %q is not a valid duration (e.g. 500ms, 5s)", d.name, v))
				continue
			}
			*d.dst = parsed
		}
	}
	if len(errs) > 0 {
		return cfg, errors.Join(errs...)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// isPlainEmail reports whether s is a bare address without a display name.
func isPlainEmail(s string) bool {
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s
}

// Validate checks the configuration values.
func (c Config) Validate() error {
	var errs []error
	if !isPlainEmail(c.From) {
		errs = append(errs, fmt.Errorf("%s: %q is not a plain email address", EnvFrom, c.From))
	}
	if c.MaxAttempts < 1 || c.MaxAttempts > maxAllowedAttempts {
		errs = append(errs, fmt.Errorf("%s: %d out of range [1,%d]", EnvMaxAttempts, c.MaxAttempts, maxAllowedAttempts))
	}
	if c.Timeout <= 0 {
		errs = append(errs, fmt.Errorf("%s: must be positive, got %s", EnvTimeout, c.Timeout))
	}
	if c.BaseBackoff < 0 {
		errs = append(errs, fmt.Errorf("%s: must not be negative, got %s", EnvBaseBackoff, c.BaseBackoff))
	}
	if c.MaxBackoff < c.BaseBackoff {
		errs = append(errs, fmt.Errorf("%s (%s) must be >= %s (%s)", EnvMaxBackoff, c.MaxBackoff, EnvBaseBackoff, c.BaseBackoff))
	}
	return errors.Join(errs...)
}

// Budget returns an upper bound on the time one notification may take across
// all attempts, including backoff sleeps. Useful for sizing a context timeout.
func (c Config) Budget() time.Duration {
	attempts := time.Duration(c.MaxAttempts)
	if attempts < 1 {
		attempts = 1
	}
	return attempts*c.Timeout + (attempts-1)*c.MaxBackoff
}

// String renders the config with the API key redacted.
func (c Config) String() string {
	key := "unset"
	if c.APIKey != "" {
		key = redacted
	}
	return fmt.Sprintf("notify.Config{APIKey:%s From:%s MaxAttempts:%d Timeout:%s BaseBackoff:%s MaxBackoff:%s}",
		key, c.From, c.MaxAttempts, c.Timeout, c.BaseBackoff, c.MaxBackoff)
}

// GoString implements fmt.GoStringer (%#v) with the API key redacted.
func (c Config) GoString() string { return c.String() }

// Format implements fmt.Formatter so every verb prints the redacted form.
func (c Config) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprint(f, c.String())
}
