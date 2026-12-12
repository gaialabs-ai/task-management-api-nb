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
	"sync"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
)

var registerTagNameOnce sync.Once

// registerTagNameFunc makes validator errors report JSON/query names instead of Go field names.
func registerTagNameFunc() {
	registerTagNameOnce.Do(func() {
		v, ok := binding.Validator.Engine().(*validator.Validate)
		if !ok {
			return
		}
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
	})
}

// respondValidationError is the single path for 400 VALIDATION_ERROR responses.
func respondValidationError(c *gin.Context, errs models.ValidationErrors) {
	if len(errs) == 0 {
		errs = models.ValidationErrors{{Field: "body", Message: "invalid request"}}
	}
	c.JSON(http.StatusBadRequest, models.ErrorResponse{
		Error: models.ErrorDetail{
			Code:    "VALIDATION_ERROR",
			Message: "Request validation failed",
			Details: []models.FieldError(errs),
		},
	})
}

// respondInvalidInput converts any binding or Validate() error into a 400 response.
func respondInvalidInput(c *gin.Context, err error) {
	respondValidationError(c, toFieldErrors(err))
}

// validatable is implemented by request models with a Validate method.
type validatable interface{ Validate() error }

// respondBindError reports a binding failure. When the failure is a struct-tag
// validation error (the body decoded fine), Validate() errors are merged in so
// clients see every problem at once.
func respondBindError(c *gin.Context, err error, req validatable) {
	errs := toFieldErrors(err)
	var ve validator.ValidationErrors
	if errors.As(err, &ve) {
		seen := map[string]bool{}
		for _, fe := range errs {
			seen[fe.Field] = true
		}
		var extra models.ValidationErrors
		if verr := req.Validate(); verr != nil {
			extra = toFieldErrors(verr)
		}
		for _, fe := range extra {
			if !seen[fe.Field] {
				errs = append(errs, fe)
			}
		}
	}
	respondValidationError(c, errs)
}

// toFieldErrors translates binding/validation/JSON errors into field-level errors
// without leaking raw error text.
func toFieldErrors(err error) models.ValidationErrors {
	var mv models.ValidationErrors
	if errors.As(err, &mv) {
		return mv
	}
	var ve validator.ValidationErrors
	if errors.As(err, &ve) {
		out := make(models.ValidationErrors, 0, len(ve))
		for _, fe := range ve {
			out = append(out, models.FieldError{Field: fe.Field(), Message: validatorMessage(fe)})
		}
		return out
	}
	var ute *json.UnmarshalTypeError
	if errors.As(err, &ute) {
		field := ute.Field
		if field == "" {
			field = "body"
		}
		return models.ValidationErrors{{Field: field, Message: "must be of type " + ute.Type.String()}}
	}
	var se *json.SyntaxError
	if errors.As(err, &se) || errors.Is(err, io.ErrUnexpectedEOF) {
		return models.ValidationErrors{{Field: "body", Message: "malformed JSON"}}
	}
	if errors.Is(err, io.EOF) {
		return models.ValidationErrors{{Field: "body", Message: "request body is required"}}
	}
	return models.ValidationErrors{{Field: "body", Message: "invalid request body"}}
}

func validatorMessage(fe validator.FieldError) string {
	isString := fe.Kind() == reflect.String
	switch fe.Tag() {
	case "required":
		return "is required"
	case "min":
		if isString {
			return fmt.Sprintf("must be at least %s characters", fe.Param())
		}
		return fmt.Sprintf("must be at least %s", fe.Param())
	case "max":
		if isString {
			return fmt.Sprintf("must be at most %s characters", fe.Param())
		}
		return fmt.Sprintf("must be at most %s", fe.Param())
	default:
		return "is invalid"
	}
}

// requireUUIDParam validates a path parameter, responding 400 and returning false when invalid.
func requireUUIDParam(c *gin.Context, name string) (string, bool) {
	v := c.Param(name)
	if _, err := uuid.Parse(v); err != nil {
		respondValidationError(c, models.ValidationErrors{{Field: name, Message: "must be a valid UUID"}})
		return "", false
	}
	return v, true
}

// Handler holds the HTTP handlers
type Handler struct {
	taskService    *services.TaskService
	commentService *services.CommentService
	startedAt      time.Time
}

// NewHandler creates a new handler instance
func NewHandler(taskService *services.TaskService) *Handler {
	registerTagNameFunc()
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
			"owner":      processOwner,
			"hostname":   hostname,
			"pid":        pid,
			"uptime":     uptime,
			"go_version": runtime.Version(),
		},
	})
}

// notFound writes a 404 NOT_FOUND response.
func notFound(c *gin.Context, err error) {
	c.JSON(http.StatusNotFound, models.ErrorResponse{
		Error: models.ErrorDetail{
			Code:    "NOT_FOUND",
			Message: err.Error(),
		},
	})
}

// listTasks handles GET /tasks
func (h *Handler) listTasks(c *gin.Context) {
	var query models.ListTasksQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		respondBindError(c, err, query)
		return
	}
	if err := query.Validate(); err != nil {
		respondInvalidInput(c, err)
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
		respondBindError(c, err, query)
		return
	}
	if err := query.Validate(); err != nil {
		respondInvalidInput(c, err)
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
	id, ok := requireUUIDParam(c, "id")
	if !ok {
		return
	}

	task, err := h.taskService.GetTask(id)
	if err != nil {
		notFound(c, err)
		return
	}

	c.JSON(http.StatusOK, task)
}

// createTask handles POST /tasks
func (h *Handler) createTask(c *gin.Context) {
	var req models.CreateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondBindError(c, err, req)
		return
	}
	if err := req.Validate(); err != nil {
		respondInvalidInput(c, err)
		return
	}

	task, err := h.taskService.CreateTask(req)
	if err != nil {
		respondValidationError(c, models.ValidationErrors{{Field: "priority", Message: "must be one of: low, medium, high, critical"}})
		return
	}

	c.Header("Location", "/api/v1/tasks/"+task.ID)
	c.JSON(http.StatusCreated, task)
}

// updateTask handles PUT /tasks/:id
func (h *Handler) updateTask(c *gin.Context) {
	id, ok := requireUUIDParam(c, "id")
	if !ok {
		return
	}

	var req models.UpdateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondBindError(c, err, req)
		return
	}
	if err := req.Validate(); err != nil {
		respondInvalidInput(c, err)
		return
	}

	task, err := h.taskService.UpdateTask(id, req)
	if err != nil {
		if err.Error() == fmt.Sprintf("task with ID %s not found", id) {
			notFound(c, err)
			return
		}
		if strings.Contains(err.Error(), "invalid") {
			respondValidationError(c, models.ValidationErrors{{Field: "body", Message: "contains an invalid value"}})
			return
		}
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "INTERNAL_ERROR",
				Message: err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, task)
}

// updateTaskStatus handles PATCH /tasks/:id/status
func (h *Handler) updateTaskStatus(c *gin.Context) {
	id, ok := requireUUIDParam(c, "id")
	if !ok {
		return
	}

	var req models.UpdateTaskStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondBindError(c, err, req)
		return
	}
	if err := req.Validate(); err != nil {
		respondInvalidInput(c, err)
		return
	}

	task, err := h.taskService.UpdateTaskStatus(id, req.Status)
	if err != nil {
		if err.Error() == fmt.Sprintf("task with ID %s not found", id) {
			notFound(c, err)
			return
		}
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{
			Error: models.ErrorDetail{
				Code:    "INTERNAL_ERROR",
				Message: err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, task)
}

// deleteTask handles DELETE /tasks/:id
func (h *Handler) deleteTask(c *gin.Context) {
	id, ok := requireUUIDParam(c, "id")
	if !ok {
		return
	}

	if err := h.taskService.DeleteTask(id); err != nil {
		notFound(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

// listComments handles GET /tasks/:id/comments
func (h *Handler) listComments(c *gin.Context) {
	taskID, ok := requireUUIDParam(c, "id")
	if !ok {
		return
	}

	response, err := h.commentService.ListComments(taskID)
	if err != nil {
		notFound(c, err)
		return
	}

	c.JSON(http.StatusOK, response)
}

// addComment handles POST /tasks/:id/comments
func (h *Handler) addComment(c *gin.Context) {
	taskID, ok := requireUUIDParam(c, "id")
	if !ok {
		return
	}

	var req models.CreateCommentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondBindError(c, err, req)
		return
	}
	if err := req.Validate(); err != nil {
		respondInvalidInput(c, err)
		return
	}

	comment, err := h.commentService.AddComment(taskID, req)
	if err != nil {
		notFound(c, err)
		return
	}

	c.JSON(http.StatusCreated, comment)
}

// deleteComment handles DELETE /tasks/:id/comments/:commentId
func (h *Handler) deleteComment(c *gin.Context) {
	taskID, ok := requireUUIDParam(c, "id")
	if !ok {
		return
	}
	commentID, ok := requireUUIDParam(c, "commentId")
	if !ok {
		return
	}

	if err := h.commentService.DeleteComment(taskID, commentID); err != nil {
		notFound(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}
