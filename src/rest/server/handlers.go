package server

import (
	"errors"
	"net/http"
	"os"
	"os/user"
	"runtime"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/validation"
	"github.com/gin-gonic/gin"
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
			"owner":      processOwner,
			"hostname":   hostname,
			"pid":        pid,
			"uptime":     uptime,
			"go_version": runtime.Version(),
		},
	})
}

// respondServiceError maps a service error onto the error envelope using the
// sentinel errors from the services package.
func respondServiceError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrTaskNotFound), errors.Is(err, services.ErrCommentNotFound):
		validation.RespondError(c, http.StatusNotFound, validation.CodeNotFound, err.Error(), nil)
	case errors.Is(err, services.ErrInvalidInput):
		validation.RespondError(c, http.StatusBadRequest, validation.CodeValidation, err.Error(), nil)
	default:
		validation.RespondError(c, http.StatusInternalServerError, validation.CodeInternal, err.Error(), nil)
	}
}

// taskID validates the :id path parameter and returns it.
func taskID(c *gin.Context) (string, bool) {
	var p models.TaskIDParam
	if !validation.BindURI(c, &p) {
		return "", false
	}
	return p.ID, true
}

// listTasks handles GET /tasks
func (h *Handler) listTasks(c *gin.Context) {
	var query models.ListTasksQuery
	if !validation.BindQuery(c, &query) {
		return
	}

	response, err := h.taskService.ListTasks(query)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, response)
}

// searchTasks handles GET /tasks/search?q=<query>
func (h *Handler) searchTasks(c *gin.Context) {
	var query models.SearchTasksQuery
	if !validation.BindQuery(c, &query) {
		return
	}

	c.JSON(http.StatusOK, h.taskService.SearchTasks(query))
}

// getTaskStats handles GET /tasks/stats
func (h *Handler) getTaskStats(c *gin.Context) {
	c.JSON(http.StatusOK, h.taskService.GetStats())
}

// getTask handles GET /tasks/:id
func (h *Handler) getTask(c *gin.Context) {
	id, ok := taskID(c)
	if !ok {
		return
	}

	task, err := h.taskService.GetTask(id)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, task)
}

// createTask handles POST /tasks
func (h *Handler) createTask(c *gin.Context) {
	var req models.CreateTaskRequest
	if !validation.BindJSON(c, &req) {
		return
	}

	task, err := h.taskService.CreateTask(req)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	c.Header("Location", "/api/v1/tasks/"+task.ID)
	c.JSON(http.StatusCreated, task)
}

// updateTask handles PUT /tasks/:id
func (h *Handler) updateTask(c *gin.Context) {
	id, ok := taskID(c)
	if !ok {
		return
	}

	var req models.UpdateTaskRequest
	if !validation.BindJSON(c, &req) {
		return
	}

	task, err := h.taskService.UpdateTask(id, req)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, task)
}

// updateTaskStatus handles PATCH /tasks/:id/status
func (h *Handler) updateTaskStatus(c *gin.Context) {
	id, ok := taskID(c)
	if !ok {
		return
	}

	var req models.UpdateTaskStatusRequest
	if !validation.BindJSON(c, &req) {
		return
	}

	task, err := h.taskService.UpdateTaskStatus(id, req.Status)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, task)
}

// deleteTask handles DELETE /tasks/:id
func (h *Handler) deleteTask(c *gin.Context) {
	id, ok := taskID(c)
	if !ok {
		return
	}

	if err := h.taskService.DeleteTask(id); err != nil {
		respondServiceError(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

// listComments handles GET /tasks/:id/comments
func (h *Handler) listComments(c *gin.Context) {
	id, ok := taskID(c)
	if !ok {
		return
	}

	response, err := h.commentService.ListComments(id)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, response)
}

// addComment handles POST /tasks/:id/comments
func (h *Handler) addComment(c *gin.Context) {
	id, ok := taskID(c)
	if !ok {
		return
	}

	var req models.CreateCommentRequest
	if !validation.BindJSON(c, &req) {
		return
	}

	comment, err := h.commentService.AddComment(id, req)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	c.JSON(http.StatusCreated, comment)
}

// deleteComment handles DELETE /tasks/:id/comments/:commentId
func (h *Handler) deleteComment(c *gin.Context) {
	var p models.CommentParams
	if !validation.BindURI(c, &p) {
		return
	}

	if err := h.commentService.DeleteComment(p.ID, p.CommentID); err != nil {
		respondServiceError(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}
