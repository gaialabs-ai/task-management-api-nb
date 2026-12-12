package server

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/user"
	"runtime"
	"strings"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/audit"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

// Handler holds the HTTP handlers
type Handler struct {
	taskService    *services.TaskService
	commentService *services.CommentService
	auditStore     audit.AuditStore
	startedAt      time.Time
}

// NewHandler creates a new handler instance
func NewHandler(taskService *services.TaskService) *Handler {
	return &Handler{
		taskService:    taskService,
		commentService: services.NewCommentService(taskService),
		auditStore:     taskService.AuditStore(),
		startedAt:      time.Now(),
	}
}

// RegisterRoutes registers all API routes
func (h *Handler) RegisterRoutes(router *gin.Engine) {
	// Health check
	router.GET("/health", h.healthCheck)

	// API v1 routes
	v1 := router.Group("/api/v1")
	{
		tasks := v1.Group("/tasks")
		{
			tasks.GET("", h.listTasks)
			tasks.GET("/search", h.searchTasks)
			tasks.GET("/stats", h.getTaskStats)
			tasks.GET("/:id", h.getTask)
			tasks.POST("", h.createTask)
			tasks.PUT("/:id", h.updateTask)
			tasks.PATCH("/:id/status", h.updateTaskStatus)
			tasks.DELETE("/:id", h.deleteTask)

			tasks.GET("/:id/history", h.taskHistory)

			tasks.GET("/:id/comments", h.listComments)
			tasks.POST("/:id/comments", h.addComment)
			tasks.DELETE("/:id/comments/:commentId", h.deleteComment)
		}

		v1.GET("/audit-events", h.listAuditEvents)
	}
}

// healthCheck handles health check requests
func (h *Handler) healthCheck(c *gin.Context) {
	uptime := time.Since(h.startedAt).Round(time.Second).String()

	processOwner := "unknown"
	if u, err := user.Current(); err == nil {
		processOwner = u.Username
	}

	hostname, _ := os.Hostname()
	pid := os.Getpid()

	c.JSON(http.StatusOK, gin.H{
		"status":    "healthy",
		"timestamp": time.Now().Format(time.RFC3339),
		"service":   "task-api-go",
		"version":   "1.1.0",
		"process": gin.H{
			"owner":      processOwner,
			"hostname":   hostname,
			"pid":        pid,
			"uptime":     uptime,
			"go_version": runtime.Version(),
		},
	})
}

// isClientInputError reports whether err is a filter validation failure or an
// invalid page token, both of which map to 400 VALIDATION_ERROR.
func isClientInputError(err error) bool {
	var ve *models.ValidationError
	return errors.As(err, &ve) || errors.Is(err, pagination.ErrInvalidToken)
}

// respondListError maps a list/search service error to a 400 for client input
// problems and a 500 otherwise.
func respondListError(c *gin.Context, err error) {
	if isClientInputError(err) {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "VALIDATION_ERROR",
				Message: err.Error(),
			},
		})
		return
	}
	c.JSON(http.StatusInternalServerError, models.ErrorResponse{
		Error: models.ErrorDetail{
			Code:    "INTERNAL_ERROR",
			Message: err.Error(),
		},
	})
}

// listTasks handles GET /tasks
func (h *Handler) listTasks(c *gin.Context) {
	var query models.ListTasksQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "VALIDATION_ERROR",
				Message: err.Error(),
			},
		})
		return
	}

	// Set default page size if not provided
	if query.PageSize == 0 {
		query.PageSize = 20
	}

	response, err := h.taskService.ListTasks(c.Request.Context(), query)
	if err != nil {
		respondListError(c, err)
		return
	}

	c.JSON(http.StatusOK, response)
}

// searchTasks handles GET /tasks/search?q=<query>
func (h *Handler) searchTasks(c *gin.Context) {
	var query models.SearchTasksQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "VALIDATION_ERROR",
				Message: "Query parameter 'q' is required",
			},
		})
		return
	}

	if query.PageSize == 0 {
		query.PageSize = 20
	}

	response, err := h.taskService.SearchTasks(c.Request.Context(), query)
	if err != nil {
		respondListError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// getTaskStats handles GET /tasks/stats
func (h *Handler) getTaskStats(c *gin.Context) {
	stats := h.taskService.GetStats(c.Request.Context())
	c.JSON(http.StatusOK, stats)
}

// getTask handles GET /tasks/:id
func (h *Handler) getTask(c *gin.Context) {
	id := c.Param("id")

	task, err := h.taskService.GetTask(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "NOT_FOUND",
				Message: err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, task)
}

// createTask handles POST /tasks
func (h *Handler) createTask(c *gin.Context) {
	var req models.CreateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "VALIDATION_ERROR",
				Message: err.Error(),
			},
		})
		return
	}

	task, err := h.taskService.CreateTask(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "VALIDATION_ERROR",
				Message: err.Error(),
			},
		})
		return
	}

	c.Header("Location", "/api/v1/tasks/"+task.ID)
	c.JSON(http.StatusCreated, task)
}

// updateTask handles PUT /tasks/:id
func (h *Handler) updateTask(c *gin.Context) {
	id := c.Param("id")

	var req models.UpdateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "VALIDATION_ERROR",
				Message: err.Error(),
			},
		})
		return
	}

	task, err := h.taskService.UpdateTask(c.Request.Context(), id, req)
	if err != nil {
		status := http.StatusInternalServerError
		code := "INTERNAL_ERROR"

		// Check if it's a not found error
		if err.Error() == fmt.Sprintf("task with ID %s not found", id) {
			status = http.StatusNotFound
			code = "NOT_FOUND"
		} else if strings.Contains(err.Error(), "invalid") {
			status = http.StatusBadRequest
			code = "VALIDATION_ERROR"
		}

		c.JSON(status, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    code,
				Message: err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, task)
}

// updateTaskStatus handles PATCH /tasks/:id/status
func (h *Handler) updateTaskStatus(c *gin.Context) {
	id := c.Param("id")

	var req models.UpdateTaskStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "VALIDATION_ERROR",
				Message: err.Error(),
			},
		})
		return
	}

	if !req.Status.IsValid() {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "VALIDATION_ERROR",
				Message: fmt.Sprintf("invalid status: %s", req.Status),
			},
		})
		return
	}

	task, err := h.taskService.UpdateTaskStatus(c.Request.Context(), id, req.Status)
	if err != nil {
		status := http.StatusInternalServerError
		code := "INTERNAL_ERROR"

		if err.Error() == fmt.Sprintf("task with ID %s not found", id) {
			status = http.StatusNotFound
			code = "NOT_FOUND"
		}

		c.JSON(status, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    code,
				Message: err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, task)
}

// deleteTask handles DELETE /tasks/:id
func (h *Handler) deleteTask(c *gin.Context) {
	id := c.Param("id")

	err := h.taskService.DeleteTask(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "NOT_FOUND",
				Message: err.Error(),
			},
		})
		return
	}

	c.Status(http.StatusNoContent)
}

// listComments handles GET /tasks/:id/comments
func (h *Handler) listComments(c *gin.Context) {
	taskID := c.Param("id")

	response, err := h.commentService.ListComments(c.Request.Context(), taskID)
	if err != nil {
		c.JSON(http.StatusNotFound, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "NOT_FOUND",
				Message: err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, response)
}

// addComment handles POST /tasks/:id/comments
func (h *Handler) addComment(c *gin.Context) {
	taskID := c.Param("id")

	var req models.CreateCommentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "VALIDATION_ERROR",
				Message: err.Error(),
			},
		})
		return
	}

	comment, err := h.commentService.AddComment(c.Request.Context(), taskID, req)
	if err != nil {
		c.JSON(http.StatusNotFound, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "NOT_FOUND",
				Message: err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusCreated, comment)
}

// deleteComment handles DELETE /tasks/:id/comments/:commentId
func (h *Handler) deleteComment(c *gin.Context) {
	taskID := c.Param("id")
	commentID := c.Param("commentId")

	err := h.commentService.DeleteComment(c.Request.Context(), taskID, commentID)
	if err != nil {
		c.JSON(http.StatusNotFound, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "NOT_FOUND",
				Message: err.Error(),
			},
		})
		return
	}

	c.Status(http.StatusNoContent)
}

// bindAuditQuery binds and validates the audit query parameters, writing the
// 400 response itself on failure.
func bindAuditQuery(c *gin.Context) (audit.ListEventsQuery, audit.Filter, bool) {
	var query audit.ListEventsQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		respondListError(c, &models.ValidationError{Message: err.Error()})
		return query, audit.Filter{}, false
	}
	filter, err := query.Validate()
	if err != nil {
		respondListError(c, err)
		return query, audit.Filter{}, false
	}
	return query, filter, true
}

// respondAuditList binds the audit query, runs list and writes the page.
func respondAuditList[T any](c *gin.Context, list func(filter audit.Filter, pageSize int, pageToken string) (T, error)) {
	query, filter, ok := bindAuditQuery(c)
	if !ok {
		return
	}

	response, err := list(filter, query.PageSize, query.PageToken)
	if err != nil {
		respondListError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// taskHistory handles GET /tasks/:id/history. It does not require the task to
// still exist: events outlive deleted tasks.
func (h *Handler) taskHistory(c *gin.Context) {
	id := c.Param("id")
	respondAuditList(c, func(filter audit.Filter, pageSize int, pageToken string) (*audit.ListResponse, error) {
		return h.auditStore.ListByTask(id, filter, pageSize, pageToken)
	})
}

// listAuditEvents handles GET /audit-events
func (h *Handler) listAuditEvents(c *gin.Context) {
	respondAuditList(c, h.auditStore.List)
}
