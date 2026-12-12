package server

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strings"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/gin-gonic/gin"
)

// exportColumns is the stable CSV column contract of GET /tasks/export.
var exportColumns = []string{
	"id", "title", "description", "status", "priority", "tags", "created_by",
	"assigned_to", "created_at", "updated_at", "due_date", "completed_at",
}

// sanitizeCSVCell neutralizes spreadsheet formula injection by prefixing cells
// that start with a formula-trigger character with a single quote.
func sanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

func formatTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// writeTasksCSV encodes tasks (header included) as CSV.
func writeTasksCSV(tasks []models.Task) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(exportColumns); err != nil {
		return nil, err
	}
	for _, t := range tasks {
		assigned := ""
		if t.AssignedTo != nil {
			assigned = *t.AssignedTo
		}
		created, updated := t.CreatedAt, t.UpdatedAt
		row := []string{
			sanitizeCSVCell(t.ID),
			sanitizeCSVCell(t.Title),
			sanitizeCSVCell(t.Description),
			sanitizeCSVCell(string(t.Status)),
			sanitizeCSVCell(string(t.Priority)),
			sanitizeCSVCell(strings.Join(t.Tags, ";")),
			sanitizeCSVCell(t.CreatedBy),
			sanitizeCSVCell(assigned),
			formatTime(&created),
			formatTime(&updated),
			formatTime(t.DueDate),
			formatTime(t.CompletedAt),
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// exportTasks handles GET /tasks/export[?status=...]
func (h *Handler) exportTasks(c *gin.Context) {
	tasks, err := h.taskService.ListAllForExport(c.Request.Context(), models.TaskStatus(c.Query("status")))
	if err != nil {
		if abortValidation(c, err) {
			return
		}
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{
			Error: models.ErrorDetail{Code: "INTERNAL_ERROR", Message: "export failed"},
		})
		return
	}

	data, err := writeTasksCSV(tasks)
	if err != nil {
		logging.FromContext(c.Request.Context()).Error("task export failed", "error", err)
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{
			Error: models.ErrorDetail{Code: "INTERNAL_ERROR", Message: "export failed"},
		})
		return
	}

	c.Header("Content-Disposition", `attachment; filename="tasks.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", data)
}
