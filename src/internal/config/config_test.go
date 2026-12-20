package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{"defaults", nil, Config{Port: "8080", GinMode: "debug"}, false},
		{"custom", map[string]string{"PORT": "3000", "GIN_MODE": "release"}, Config{Port: "3000", GinMode: "release"}, false},
		{"test mode", map[string]string{"GIN_MODE": "test"}, Config{Port: "8080", GinMode: "test"}, false},
		{"non numeric port", map[string]string{"PORT": "abc"}, Config{}, true},
		{"port zero", map[string]string{"PORT": "0"}, Config{}, true},
		{"port too large", map[string]string{"PORT": "65536"}, Config{}, true},
		{"bad mode", map[string]string{"GIN_MODE": "prod"}, Config{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Load(env(tt.env))
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
