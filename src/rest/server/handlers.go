package server

import (
	"net/http"
	"os"
	"os/user"
	"runtime"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/apierror"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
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

// validateUUID checks that a path parameter is a well-formed UUID. The
// returned error is an *apierror.Error naming the parameter in its details.
func validateUUID(param, value string) error {
	if _, err := uuid.Parse(value); err != nil {
		return apierror.Validation(
			"invalid path parameter",
			apierror.FieldError{Field: param, Message: "must be a valid UUID"},
		)
	}
	return nil
}

// listTasks handles GET /tasks
func (h *Handler) listTasks(c *gin.Context) {
	var query models.ListTasksQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		apierror.Write(c, apierror.FromQueryError(err))
		return
	}

	// Set default page size if not provided
	if query.PageSize == 0 {
		query.PageSize = 20
	}

	response, err := h.taskService.ListTasks(query)
	if err != nil {
		apierror.Write(c, err)
		return
	}

	c.JSON(http.StatusOK, response)
}

// searchTasks handles GET /tasks/search?q=<query>
func (h *Handler) searchTasks(c *gin.Context) {
	var query models.SearchTasksQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		apiErr := apierror.FromQueryError(err)
		// Preserve the message clients saw before the envelope change.
		apiErr.Message = "Query parameter 'q' is required"
		apierror.Write(c, apiErr)
		return
	}

	if query.PageSize == 0 {
		query.PageSize = 20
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
	id := c.Param("id")
	if err := validateUUID("id", id); err != nil {
		apierror.Write(c, err)
		return
	}

	task, err := h.taskService.GetTask(id)
	if err != nil {
		apierror.Write(c, err)
		return
	}

	c.JSON(http.StatusOK, task)
}

// createTask handles POST /tasks
func (h *Handler) createTask(c *gin.Context) {
	var req models.CreateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.Write(c, apierror.FromBindError(err))
		return
	}

	task, err := h.taskService.CreateTask(req)
	if err != nil {
		apierror.Write(c, err)
		return
	}

	c.Header("Location", "/api/v1/tasks/"+task.ID)
	c.JSON(http.StatusCreated, task)
}

// updateTask handles PUT /tasks/:id
func (h *Handler) updateTask(c *gin.Context) {
	id := c.Param("id")
	if err := validateUUID("id", id); err != nil {
		apierror.Write(c, err)
		return
	}

	var req models.UpdateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.Write(c, apierror.FromBindError(err))
		return
	}

	task, err := h.taskService.UpdateTask(id, req)
	if err != nil {
		apierror.Write(c, err)
		return
	}

	c.JSON(http.StatusOK, task)
}

// updateTaskStatus handles PATCH /tasks/:id/status
func (h *Handler) updateTaskStatus(c *gin.Context) {
	id := c.Param("id")
	if err := validateUUID("id", id); err != nil {
		apierror.Write(c, err)
		return
	}

	var req models.UpdateTaskStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.Write(c, apierror.FromBindError(err))
		return
	}

	task, err := h.taskService.UpdateTaskStatus(id, req.Status)
	if err != nil {
		apierror.Write(c, err)
		return
	}

	c.JSON(http.StatusOK, task)
}

// deleteTask handles DELETE /tasks/:id
func (h *Handler) deleteTask(c *gin.Context) {
	id := c.Param("id")
	if err := validateUUID("id", id); err != nil {
		apierror.Write(c, err)
		return
	}

	if err := h.taskService.DeleteTask(id); err != nil {
		apierror.Write(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

// listComments handles GET /tasks/:id/comments
func (h *Handler) listComments(c *gin.Context) {
	taskID := c.Param("id")
	if err := validateUUID("id", taskID); err != nil {
		apierror.Write(c, err)
		return
	}

	response, err := h.commentService.ListComments(taskID)
	if err != nil {
		apierror.Write(c, err)
		return
	}

	c.JSON(http.StatusOK, response)
}

// addComment handles POST /tasks/:id/comments
func (h *Handler) addComment(c *gin.Context) {
	taskID := c.Param("id")
	if err := validateUUID("id", taskID); err != nil {
		apierror.Write(c, err)
		return
	}

	var req models.CreateCommentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.Write(c, apierror.FromBindError(err))
		return
	}

	comment, err := h.commentService.AddComment(taskID, req)
	if err != nil {
		apierror.Write(c, err)
		return
	}

	c.JSON(http.StatusCreated, comment)
}

// deleteComment handles DELETE /tasks/:id/comments/:commentId
func (h *Handler) deleteComment(c *gin.Context) {
	taskID := c.Param("id")
	commentID := c.Param("commentId")
	if err := validateUUID("id", taskID); err != nil {
		apierror.Write(c, err)
		return
	}
	if err := validateUUID("commentId", commentID); err != nil {
		apierror.Write(c, err)
		return
	}

	if err := h.commentService.DeleteComment(taskID, commentID); err != nil {
		apierror.Write(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}
