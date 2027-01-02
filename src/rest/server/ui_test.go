package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestServeUI(t *testing.T) {
	elementIDs := []string{
		"create-form", "task-title", "task-description", "task-priority",
		"show-archived", "error-message", "task-list", "empty-message", "load-more",
	}
	var mainElements []string
	for _, id := range elementIDs {
		mainElements = append(mainElements, `id="`+id+`"`)
	}

	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantType   string
		wantInBody []string
		notInBody  []string
	}{
		{"page", "/", http.StatusOK, "text/html; charset=utf-8", mainElements, nil},
		{"no innerHTML", "/", http.StatusOK, "text/html; charset=utf-8", nil, []string{"innerHTML"}},
		{"unregistered path", "/nope", http.StatusNotFound, "text/plain", nil, mainElements},
		{"no static files", "/index.html", http.StatusNotFound, "text/plain", nil, mainElements},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			engine, _ := newTestEngine(t)
			w := do(engine, http.MethodGet, tc.path, "")
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tc.wantStatus)
			}
			if got := w.Header().Get("Content-Type"); got != tc.wantType {
				t.Errorf("Content-Type = %q, want %q", got, tc.wantType)
			}
			body := w.Body.String()
			for _, want := range tc.wantInBody {
				if !strings.Contains(body, want) {
					t.Errorf("body is missing %q", want)
				}
			}
			for _, unwanted := range tc.notInBody {
				if strings.Contains(body, unwanted) {
					t.Errorf("body contains %q", unwanted)
				}
			}
		})
	}
}
