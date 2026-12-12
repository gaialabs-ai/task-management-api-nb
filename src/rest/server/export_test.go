package server

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
)

func parseCSV(t *testing.T, body string) [][]string {
	t.Helper()
	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil {
		t.Fatalf("invalid csv %q: %v", body, err)
	}
	return rows
}

func TestExportCSVHeadersAndColumns(t *testing.T) {
	r := newTestRouter(t)
	createTask(t, r, map[string]interface{}{
		"title": "Plain, with comma", "description": "line1\nline2 \"quoted\"",
		"priority": "high", "tags": []string{"a", "b"}, "assigned_to": "bob",
		"due_date": "2030-01-02T03:04:05Z",
	})
	w := do(t, r, http.MethodGet, "/api/v1/tasks/export", nil)
	expectStatus(t, w, http.StatusOK)
	if ct := w.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Errorf("content-type = %q", ct)
	}
	if cd := w.Header().Get("Content-Disposition"); cd != `attachment; filename="tasks.csv"` {
		t.Errorf("content-disposition = %q", cd)
	}
	rows := parseCSV(t, w.Body.String())
	want := "id,title,description,status,priority,tags,created_by,assigned_to,created_at,updated_at,due_date,completed_at"
	if strings.Join(rows[0], ",") != want {
		t.Errorf("header = %v", rows[0])
	}
	var found []string
	for _, row := range rows[1:] {
		if row[1] == "Plain, with comma" {
			found = row
		}
	}
	if found == nil {
		t.Fatal("created task missing from export")
	}
	if found[2] != "line1\nline2 \"quoted\"" || found[5] != "a;b" || found[7] != "bob" ||
		found[10] != "2030-01-02T03:04:05Z" || found[11] != "" {
		t.Errorf("unexpected row: %q", found)
	}
	if _, err := time.Parse(time.RFC3339, found[8]); err != nil {
		t.Errorf("created_at not RFC3339: %q", found[8])
	}
}

func TestExportRouteNotCapturedByID(t *testing.T) {
	r := newTestRouter(t)
	w := do(t, r, http.MethodGet, "/api/v1/tasks/export", nil)
	expectStatus(t, w, http.StatusOK)
	if strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Errorf("export was routed to /:id")
	}
}

func TestExportFormulaInjectionNeutralized(t *testing.T) {
	r := newTestRouter(t)
	for _, title := range []string{"=SUM(1)", "+1", "-1", "@cmd", "\tx"} {
		createTask(t, r, map[string]interface{}{"title": title, "description": "=evil"})
	}
	rows := parseCSV(t, do(t, r, http.MethodGet, "/api/v1/tasks/export", nil).Body.String())
	seen := 0
	for _, row := range rows[1:] {
		if strings.HasPrefix(row[2], "'=") {
			seen++
			if !strings.HasPrefix(row[1], "'") {
				t.Errorf("title not prefixed: %q", row[1])
			}
		}
	}
	if seen != 5 {
		t.Errorf("expected 5 sanitized rows, got %d", seen)
	}
}

func TestSanitizeCSVCell(t *testing.T) {
	cases := map[string]string{"": "", "abc": "abc", "=a": "'=a", "+a": "'+a", "-a": "'-a", "@a": "'@a", "\ta": "'\ta", "\ra": "'\ra", "a=": "a="}
	for in, want := range cases {
		if got := sanitizeCSVCell(in); got != want {
			t.Errorf("sanitizeCSVCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExportStatusFilterAndValidation(t *testing.T) {
	r := newTestRouter(t)
	task := createTask(t, r, map[string]interface{}{"title": "done"})
	do(t, r, http.MethodPatch, "/api/v1/tasks/"+task.ID+"/status", map[string]string{"status": "completed"})

	rows := parseCSV(t, do(t, r, http.MethodGet, "/api/v1/tasks/export?status=completed", nil).Body.String())
	if len(rows) != 2 || rows[1][0] != task.ID || rows[1][3] != "completed" || rows[1][11] == "" {
		t.Errorf("filtered rows = %v", rows)
	}
	expectError(t, do(t, r, http.MethodGet, "/api/v1/tasks/export?status=bogus", nil), http.StatusBadRequest, "VALIDATION_ERROR")
}

func TestExportEmptyResultHeaderOnly(t *testing.T) {
	r := newTestRouter(t)
	rows := parseCSV(t, do(t, r, http.MethodGet, "/api/v1/tasks/export?status=on_hold", nil).Body.String())
	if len(rows) != 1 {
		t.Errorf("expected header only, got %v", rows)
	}
}

func TestExportDeterministicOrder(t *testing.T) {
	r := newTestRouter(t)
	// created_at comes from the clock here, so a tie is not guaranteed; the
	// explicit (created_at, id) tie-break is covered with fixed timestamps in
	// services.TestListAllForExportOrderingAndTieBreak. This test asserts
	// stability, completeness and non-decreasing order, which hold either way.
	created := map[string]bool{}
	for i := 0; i < 5; i++ {
		created[createTask(t, r, map[string]interface{}{"title": "t"}).ID] = true
	}
	first := do(t, r, http.MethodGet, "/api/v1/tasks/export", nil).Body.String()
	for i := 0; i < 5; i++ {
		if again := do(t, r, http.MethodGet, "/api/v1/tasks/export", nil).Body.String(); again != first {
			t.Fatal("export order not stable")
		}
	}
	rows := parseCSV(t, first)
	got := 0
	for _, row := range rows[1:] {
		if created[row[0]] {
			got++
		}
	}
	if got != len(created) {
		t.Errorf("export contains %d of %d created tasks", got, len(created))
	}
	for i := 2; i < len(rows); i++ {
		prev, cur := rows[i-1], rows[i]
		// The CSV timestamp has second resolution while the server sorts on the
		// full time, so only the timestamp column is comparable here.
		if prev[8] > cur[8] {
			t.Errorf("rows out of order: %v then %v", prev[:1], cur[:1])
		}
	}
}

func TestExportAndStatsDoNotWriteAudit(t *testing.T) {
	audit := services.NewAuditService()
	tasks := services.NewTaskService(audit)
	r := NewRouter(logging.New("error", "json", &bytes.Buffer{}), tasks, audit)
	created := createTask(t, r, map[string]interface{}{"title": "x"})
	count := func() int {
		w := do(t, r, http.MethodGet, "/api/v1/tasks/"+created.ID+"/audit", nil)
		expectStatus(t, w, http.StatusOK)
		return strings.Count(w.Body.String(), `"action"`)
	}
	before := count()
	do(t, r, http.MethodGet, "/api/v1/tasks/export", nil)
	do(t, r, http.MethodGet, "/api/v1/tasks/stats", nil)
	if after := count(); after != before {
		t.Errorf("audit entries changed %d -> %d", before, after)
	}
}

func TestStatsZeroFilledJSONKeys(t *testing.T) {
	r := newTestRouter(t)
	w := do(t, r, http.MethodGet, "/api/v1/tasks/stats", nil)
	expectStatus(t, w, http.StatusOK)
	var raw map[string]interface{}
	decode(t, w, &raw)
	if _, ok := raw["total"]; !ok {
		t.Error("missing total")
	}
	byStatus, _ := raw["by_status"].(map[string]interface{})
	for _, k := range []string{"pending", "in_progress", "completed", "cancelled", "on_hold"} {
		if _, ok := byStatus[k]; !ok {
			t.Errorf("by_status missing %q: %v", k, byStatus)
		}
	}
	if _, ok := raw["by_priority"]; !ok {
		t.Error("missing by_priority")
	}
}
