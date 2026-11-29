package notify

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func clearEnv(t *testing.T) {
	for _, k := range []string{EnvAPIKey, EnvFrom, EnvMaxAttempts, EnvTimeout, EnvBaseBackoff, EnvMaxBackoff} {
		t.Setenv(k, "")
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	clearEnv(t)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg != DefaultConfig() {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestLoadConfigOverrides(t *testing.T) {
	clearEnv(t)
	t.Setenv(EnvAPIKey, testKey)
	t.Setenv(EnvFrom, "noreply@example.com")
	t.Setenv(EnvMaxAttempts, "5")
	t.Setenv(EnvTimeout, "3s")
	t.Setenv(EnvBaseBackoff, "10ms")
	t.Setenv(EnvMaxBackoff, "1s")
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	want := Config{APIKey: testKey, From: "noreply@example.com", MaxAttempts: 5, Timeout: 3 * time.Second,
		BaseBackoff: 10 * time.Millisecond, MaxBackoff: time.Second}
	if cfg != want {
		t.Errorf("cfg = %#v", cfg)
	}
}

func TestLoadConfigInvalid(t *testing.T) {
	cases := map[string]map[string]string{
		"attempts nan":   {EnvMaxAttempts: "x"},
		"attempts zero":  {EnvMaxAttempts: "0"},
		"attempts large": {EnvMaxAttempts: "99"},
		"bad timeout":    {EnvTimeout: "fast"},
		"zero timeout":   {EnvTimeout: "0s"},
		"bad from":       {EnvFrom: "not-an-email"},
		"max<base":       {EnvBaseBackoff: "5s", EnvMaxBackoff: "1s"},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv(EnvAPIKey, testKey)
			for k, v := range env {
				t.Setenv(k, v)
			}
			_, err := LoadConfig()
			if err == nil {
				t.Fatal("expected error")
			}
			if strings.Contains(err.Error(), testKey) {
				t.Errorf("error leaks key: %v", err)
			}
		})
	}
}

func TestConfigRedaction(t *testing.T) {
	cfg := DefaultConfig()
	cfg.APIKey = testKey
	outputs := []string{
		cfg.String(), cfg.GoString(),
		fmt.Sprintf("%v", cfg), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%#v", cfg),
		fmt.Sprintf("%s", cfg), fmt.Sprint(&cfg), fmt.Sprintf("%v", []Config{cfg}),
	}
	for _, o := range outputs {
		if strings.Contains(o, testKey) || strings.Contains(o, "super-secret") {
			t.Errorf("leaked key: %s", o)
		}
		if !strings.Contains(o, redacted) {
			t.Errorf("missing redaction marker: %s", o)
		}
	}
	if s := DefaultConfig().String(); !strings.Contains(s, "APIKey:unset") {
		t.Errorf("unset key rendering: %s", s)
	}
}

func TestBudget(t *testing.T) {
	cfg := Config{MaxAttempts: 3, Timeout: time.Second, MaxBackoff: 2 * time.Second}
	if got := cfg.Budget(); got != 7*time.Second {
		t.Errorf("Budget = %v", got)
	}
}
