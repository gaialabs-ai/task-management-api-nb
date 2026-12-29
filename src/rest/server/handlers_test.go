package server

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

func TestHealthCheck(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name           string
		serviceVersion string
		wantVersion    string
	}{
		{name: "empty SERVICE_VERSION reports the default", serviceVersion: "", wantVersion: "7.3.1"},
		{name: "SERVICE_VERSION overrides the default", serviceVersion: "9.9.9", wantVersion: "9.9.9"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// NewHandler reads SERVICE_VERSION, so set it before building the router.
			t.Setenv("SERVICE_VERSION", tt.serviceVersion)
			router := gin.New()
			NewHandler(services.NewTaskService()).RegisterRoutes(router)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

			if rec.Code != http.StatusOK {
				t.Fatalf("status code = %d, want %d", rec.Code, http.StatusOK)
			}
			contentType := rec.Header().Get("Content-Type")
			if mediaType, _, err := mime.ParseMediaType(contentType); err != nil || mediaType != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", contentType)
			}

			// Decode into a map, not a struct, so a missing or renamed key is caught.
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode body %q: %v", rec.Body.String(), err)
			}

			exact := map[string]string{
				"status":  "healthy",
				"service": "task-api-go",
				"version": tt.wantVersion,
			}
			for key, want := range exact {
				if got := body[key]; got != want {
					t.Errorf("%s = %#v, want %q", key, got, want)
				}
			}

			// The remaining values depend on the host and the clock.
			timestamp, ok := body["timestamp"].(string)
			if !ok {
				t.Errorf("timestamp = %#v, want a string", body["timestamp"])
			} else if _, err := time.Parse(time.RFC3339, timestamp); err != nil {
				t.Errorf("timestamp %q is not RFC 3339: %v", timestamp, err)
			}

			process, ok := body["process"].(map[string]any)
			if !ok {
				t.Fatalf("process = %#v, want an object", body["process"])
			}
			for _, key := range []string{"owner", "hostname", "pid", "uptime", "go_version"} {
				if _, ok := process[key]; !ok {
					t.Errorf("process.%s is missing", key)
				}
			}
		})
	}
}
