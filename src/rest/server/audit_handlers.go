package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/audit"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/gin-gonic/gin"
)

const (
	// ActorHeader names the request header identifying who performs a mutation.
	ActorHeader = "X-Actor"

	defaultAuditLimit = 50
	maxAuditLimit     = 200
)

// actorContext returns the request context carrying the X-Actor header value.
func (h *Handler) actorContext(c *gin.Context) context.Context {
	return audit.WithActor(c.Request.Context(), strings.TrimSpace(c.GetHeader(ActorHeader)))
}

// auditResponse is the paged response of the audit endpoints.
type auditResponse struct {
	Entries []audit.Entry `json:"entries"`
	Total   int           `json:"total_count"`
	Offset  int           `json:"offset"`
	Limit   int           `json:"limit"`
}

// parseAuditPage reads the offset and limit query parameters.
func parseAuditPage(c *gin.Context) (audit.Page, bool) {
	p := audit.Page{Offset: 0, Limit: defaultAuditLimit}
	if v := c.Query("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			badAuditParam(c, "offset must be a non-negative integer")
			return p, false
		}
		p.Offset = n
	}
	if v := c.Query("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			badAuditParam(c, "limit must be a positive integer")
			return p, false
		}
		if n > maxAuditLimit {
			n = maxAuditLimit
		}
		p.Limit = n
	}
	return p, true
}

func badAuditParam(c *gin.Context, msg string) {
	c.JSON(http.StatusBadRequest, models.ErrorResponse{
		Error: models.ErrorDetail{Code: "VALIDATION_ERROR", Message: msg},
	})
}

func writeAudit(c *gin.Context, p audit.Page, r audit.Result) {
	c.JSON(http.StatusOK, auditResponse{Entries: r.Entries, Total: r.Total, Offset: p.Offset, Limit: p.Limit})
}

// listAudit handles GET /audit
func (h *Handler) listAudit(c *gin.Context) {
	p, ok := parseAuditPage(c)
	if !ok {
		return
	}
	writeAudit(c, p, h.taskService.AuditStore().List(p))
}

// listTaskAudit handles GET /tasks/:id/audit. The trail of a deleted task
// remains readable.
func (h *Handler) listTaskAudit(c *gin.Context) {
	p, ok := parseAuditPage(c)
	if !ok {
		return
	}
	writeAudit(c, p, h.taskService.AuditStore().ListByTask(c.Param("id"), p))
}
