package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func lookupFrom(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestFromLookup(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr string
	}{
		{"defaults", nil, Config{8080, "release", "*"}, ""},
		{"empty values use defaults", map[string]string{"PORT": "", "GIN_MODE": " "}, Config{8080, "release", "*"}, ""},
		{"port min", map[string]string{"PORT": "1"}, Config{1, "release", "*"}, ""},
		{"port max", map[string]string{"PORT": "65535"}, Config{65535, "release", "*"}, ""},
		{"port zero", map[string]string{"PORT": "0"}, Config{}, "PORT"},
		{"port too big", map[string]string{"PORT": "65536"}, Config{}, "PORT"},
		{"port negative", map[string]string{"PORT": "-1"}, Config{}, "PORT"},
		{"port non numeric", map[string]string{"PORT": "abc"}, Config{}, "PORT"},
		{"mode debug", map[string]string{"GIN_MODE": "debug"}, Config{8080, "debug", "*"}, ""},
		{"mode test", map[string]string{"GIN_MODE": "test"}, Config{8080, "test", "*"}, ""},
		{"mode invalid", map[string]string{"GIN_MODE": "prod"}, Config{}, "GIN_MODE"},
		{"cors origin", map[string]string{"CORS_ALLOWED_ORIGIN": "https://example.com:8443"}, Config{8080, "release", "https://example.com:8443"}, ""},
		{"cors star", map[string]string{"CORS_ALLOWED_ORIGIN": "*"}, Config{8080, "release", "*"}, ""},
		{"cors with path", map[string]string{"CORS_ALLOWED_ORIGIN": "https://example.com/app"}, Config{}, "CORS_ALLOWED_ORIGIN"},
		{"cors no scheme", map[string]string{"CORS_ALLOWED_ORIGIN": "example.com"}, Config{}, "CORS_ALLOWED_ORIGIN"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FromLookup(lookupFrom(tt.env))
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestFromLookup_ReportsAllErrors(t *testing.T) {
	_, err := FromLookup(lookupFrom(map[string]string{"PORT": "x", "GIN_MODE": "y"}))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "PORT")
	assert.Contains(t, err.Error(), "GIN_MODE")
}

func TestAddr(t *testing.T) {
	assert.Equal(t, ":9000", Config{Port: 9000}.Addr())
}

func TestLoad(t *testing.T) {
	t.Setenv(EnvPort, "9090")
	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, 9090, cfg.Port)

	t.Setenv(EnvPort, "nope")
	_, err = Load()
	require.Error(t, err)
}
