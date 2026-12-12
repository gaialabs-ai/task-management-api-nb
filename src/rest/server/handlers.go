package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/user"
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
)

// Handler holds the HTTP handlers
type Handler struct {
	taskService    *services.TaskService
	commentService *services.CommentService
	startedAt      time.Time
}

// NewHandler creates a new handler instance
func NewHandler(taskService *services.TaskService) *Handler {
	return &Handler{
		taskService:    taskService,
		commentService: services.NewCommentService(taskService),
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

			tasks.GET("/:id/comments", h.listComments)
			tasks.POST("/:id/comments", h.addComment)
			tasks.DELETE("/:id/comments/:commentId", h.deleteComment)
		}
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
			"owner":    processOwner,
			"hostname": hostname,
			"pid":      pid,
			"uptime":   uptime,
			"go_version": runtime.Version(),
		},
	})
}

// validationErrorMessage is the top-level message of all validation responses.
const validationErrorMessage = "validation failed"

func init() {
	// Report validator errors using JSON (or form) field names.
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		v.RegisterTagNameFunc(func(f reflect.StructField) string {
			for _, key := range []string{"json", "form"} {
				name := strings.SplitN(f.Tag.Get(key), ",", 2)[0]
				if name == "-" {
					return ""
				}
				if name != "" {
					return name
				}
			}
			return f.Name
		})
	}
}

// validatorMessage builds a human readable message for a validator field error.
func validatorMessage(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return fe.Field() + " is required"
	case "min":
		return fmt.Sprintf("%s must be at least %s", fe.Field(), fe.Param())
	case "max":
		return fmt.Sprintf("%s must be at most %s", fe.Field(), fe.Param())
	default:
		return fmt.Sprintf("%s is invalid", fe.Field())
	}
}

// toFieldErrors converts any binding/validation error into per-field errors
// without exposing raw error text.
func toFieldErrors(err error) []models.FieldError {
	var modelErrs models.ValidationErrors
	if errors.As(err, &modelErrs) {
		return modelErrs
	}

	var valErrs validator.ValidationErrors
	if errors.As(err, &valErrs) {
		out := make([]models.FieldError, 0, len(valErrs))
		for _, fe := range valErrs {
			out = append(out, models.FieldError{Field: fe.Field(), Message: validatorMessage(fe)})
		}
		return out
	}

	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.Is(err, io.EOF):
		return []models.FieldError{{Field: "body", Message: "request body must not be empty"}}
	case errors.As(err, &syntaxErr), errors.Is(err, io.ErrUnexpectedEOF):
		return []models.FieldError{{Field: "body", Message: "request body is not valid JSON"}}
	case errors.As(err, &typeErr):
		field := typeErr.Field
		if field == "" {
			field = "body"
		}
		return []models.FieldError{{Field: field, Message: fmt.Sprintf("must be of type %s", typeErr.Type.String())}}
	}

	return []models.FieldError{{Field: "body", Message: "invalid request"}}
}

// respondValidationError writes a 400 VALIDATION_ERROR response with per-field details.
func respondValidationError(c *gin.Context, err error) {
	c.JSON(http.StatusBadRequest, models.ErrorResponse{
		Error: models.ErrorDetail{
			Code:    "VALIDATION_ERROR",
			Message: validationErrorMessage,
			Details: toFieldErrors(err),
		},
	})
}

// respondInvalidID writes a 400 response for a path parameter that is not a UUID.
func respondInvalidID(c *gin.Context, field string) {
	respondValidationError(c, models.ValidationErrors{{Field: field, Message: field + " must be a valid UUID"}})
}

// validUUIDParam reads a path parameter and responds with 400 if it is not a UUID.
func validUUIDParam(c *gin.Context, name string) (string, bool) {
	id := c.Param(name)
	if _, err := uuid.Parse(id); err != nil {
		field := name
		respondInvalidID(c, field)
		return "", false
	}
	return id, true
}

// bindJSON binds and validates a JSON body, responding with 400 on failure.
func bindJSON(c *gin.Context, req interface{ Validate() error }) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		respondValidationError(c, err)
		return false
	}
	if err := req.Validate(); err != nil {
		respondValidationError(c, err)
		return false
	}
	return true
}

func respondNotFound(c *gin.Context, err error) {
	c.JSON(http.StatusNotFound, models.ErrorResponse{
		Error: models.ErrorDetail{Code: "NOT_FOUND", Message: err.Error()},
	})
}

// listTasks handles GET /tasks
func (h *Handler) listTasks(c *gin.Context) {
	var query models.ListTasksQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		respondValidationError(c, err)
		return
	}
	if query.PageSize == 0 {
		query.PageSize = models.DefaultPageSize
	}
	if err := query.Validate(); err != nil {
		respondValidationError(c, err)
		return
	}

	response, err := h.taskService.ListTasks(query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "INTERNAL_ERROR",
				Message: err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, response)
}

// searchTasks handles GET /tasks/search?q=<query>
func (h *Handler) searchTasks(c *gin.Context) {
	var query models.SearchTasksQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		respondValidationError(c, err)
		return
	}
	if query.PageSize == 0 {
		query.PageSize = models.DefaultPageSize
	}
	if err := query.Validate(); err != nil {
		respondValidationError(c, err)
		return
	}

	response := h.taskService.SearchTasks(query)
	c.JSON(http.StatusOK, response)
}

// getTaskStats handles GET /tasks/stats
func (h *Handler) getTaskStats(c *gin.Context) {
	stats := h.taskService.GetStats()
	c.JSON(http.StatusOK, stats)
}

// getTask handles GET /tasks/:id
func (h *Handler) getTask(c *gin.Context) {
	id, ok := validUUIDParam(c, "id")
	if !ok {
		return
	}

	task, err := h.taskService.GetTask(id)
	if err != nil {
		respondNotFound(c, err)
		return
	}

	c.JSON(http.StatusOK, task)
}

// createTask handles POST /tasks
func (h *Handler) createTask(c *gin.Context) {
	var req models.CreateTaskRequest
	if !bindJSON(c, &req) {
		return
	}

	task, err := h.taskService.CreateTask(req)
	if err != nil {
		// Service-level validation (e.g. invalid priority)
		respondValidationError(c, models.ValidationErrors{{Field: "body", Message: err.Error()}})
		return
	}

	c.Header("Location", "/api/v1/tasks/"+task.ID)
	c.JSON(http.StatusCreated, task)
}

// updateTask handles PUT /tasks/:id
func (h *Handler) updateTask(c *gin.Context) {
	id, ok := validUUIDParam(c, "id")
	if !ok {
		return
	}

	var req models.UpdateTaskRequest
	if !bindJSON(c, &req) {
		return
	}

	task, err := h.taskService.UpdateTask(id, req)
	if err != nil {
		if err.Error() == fmt.Sprintf("task with ID %s not found", id) {
			respondNotFound(c, err)
		} else if strings.Contains(err.Error(), "invalid") {
			respondValidationError(c, models.ValidationErrors{{Field: "body", Message: err.Error()}})
		} else {
			c.JSON(http.StatusInternalServerError, models.ErrorResponse{
				Error: models.ErrorDetail{Code: "INTERNAL_ERROR", Message: err.Error()},
			})
		}
		return
	}

	c.JSON(http.StatusOK, task)
}

// updateTaskStatus handles PATCH /tasks/:id/status
func (h *Handler) updateTaskStatus(c *gin.Context) {
	id, ok := validUUIDParam(c, "id")
	if !ok {
		return
	}

	var req models.UpdateTaskStatusRequest
	if !bindJSON(c, &req) {
		return
	}

	task, err := h.taskService.UpdateTaskStatus(id, req.Status)
	if err != nil {
		if err.Error() == fmt.Sprintf("task with ID %s not found", id) {
			respondNotFound(c, err)
		} else {
			c.JSON(http.StatusInternalServerError, models.ErrorResponse{
				Error: models.ErrorDetail{Code: "INTERNAL_ERROR", Message: err.Error()},
			})
		}
		return
	}

	c.JSON(http.StatusOK, task)
}

// deleteTask handles DELETE /tasks/:id
func (h *Handler) deleteTask(c *gin.Context) {
	id, ok := validUUIDParam(c, "id")
	if !ok {
		return
	}

	if err := h.taskService.DeleteTask(id); err != nil {
		respondNotFound(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

// listComments handles GET /tasks/:id/comments
func (h *Handler) listComments(c *gin.Context) {
	taskID, ok := validUUIDParam(c, "id")
	if !ok {
		return
	}

	response, err := h.commentService.ListComments(taskID)
	if err != nil {
		respondNotFound(c, err)
		return
	}

	c.JSON(http.StatusOK, response)
}

// addComment handles POST /tasks/:id/comments
func (h *Handler) addComment(c *gin.Context) {
	taskID, ok := validUUIDParam(c, "id")
	if !ok {
		return
	}

	var req models.CreateCommentRequest
	if !bindJSON(c, &req) {
		return
	}

	comment, err := h.commentService.AddComment(taskID, req)
	if err != nil {
		respondNotFound(c, err)
		return
	}

	c.JSON(http.StatusCreated, comment)
}

// deleteComment handles DELETE /tasks/:id/comments/:commentId
func (h *Handler) deleteComment(c *gin.Context) {
	taskID, ok := validUUIDParam(c, "id")
	if !ok {
		return
	}
	commentID, ok := validUUIDParam(c, "commentId")
	if !ok {
		return
	}

	if err := h.commentService.DeleteComment(taskID, commentID); err != nil {
		respondNotFound(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}
