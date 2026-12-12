package config

import "testing"

func TestLoad(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want Config
	}{
		{
			name: "defaults",
			env:  map[string]string{},
			want: Config{Port: "8080", GinMode: "", LogLevel: "info", LogFormat: "text"},
		},
		{
			name: "custom port",
			env:  map[string]string{"PORT": "3000"},
			want: Config{Port: "3000", LogLevel: "info", LogFormat: "text"},
		},
		{
			name: "release mode defaults to json",
			env:  map[string]string{"GIN_MODE": "release"},
			want: Config{Port: "8080", GinMode: "release", LogLevel: "info", LogFormat: "json"},
		},
		{
			name: "release mode explicit text",
			env:  map[string]string{"GIN_MODE": "release", "LOG_FORMAT": "text"},
			want: Config{Port: "8080", GinMode: "release", LogLevel: "info", LogFormat: "text"},
		},
		{
			name: "debug mode explicit json",
			env:  map[string]string{"GIN_MODE": "debug", "LOG_FORMAT": "JSON"},
			want: Config{Port: "8080", GinMode: "debug", LogLevel: "info", LogFormat: "json"},
		},
		{
			name: "log level debug",
			env:  map[string]string{"LOG_LEVEL": "debug"},
			want: Config{Port: "8080", LogLevel: "debug", LogFormat: "text"},
		},
		{
			name: "log level uppercase",
			env:  map[string]string{"LOG_LEVEL": "WARN"},
			want: Config{Port: "8080", LogLevel: "warn", LogFormat: "text"},
		},
		{
			name: "invalid log level falls back",
			env:  map[string]string{"LOG_LEVEL": "verbose"},
			want: Config{Port: "8080", LogLevel: "info", LogFormat: "text"},
		},
		{
			name: "invalid log format falls back",
			env:  map[string]string{"LOG_FORMAT": "xml", "GIN_MODE": "release"},
			want: Config{Port: "8080", GinMode: "release", LogLevel: "info", LogFormat: "json"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range []string{"PORT", "GIN_MODE", "LOG_LEVEL", "LOG_FORMAT"} {
				t.Setenv(k, "")
			}
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			got := Load()
			if got != tt.want {
				t.Errorf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
