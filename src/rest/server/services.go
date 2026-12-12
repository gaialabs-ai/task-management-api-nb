package server

import "github.com/cloudstreet-dev/task-management-api-nb/internal/models"

// TaskService is the task behaviour the handlers depend on. It is satisfied
// by *services.TaskService and can be faked in tests.
type TaskService interface {
	ListTasks(query models.ListTasksQuery) (*models.ListTasksResponse, error)
	GetTask(id string) (*models.Task, error)
	CreateTask(req models.CreateTaskRequest) (*models.Task, error)
	UpdateTask(id string, req models.UpdateTaskRequest) (*models.Task, error)
	UpdateTaskStatus(id string, status models.TaskStatus) (*models.Task, error)
	DeleteTask(id string) error
	GetStats() *models.TaskStats
	SearchTasks(query models.SearchTasksQuery) (*models.SearchTasksResponse, error)
}

// CommentService is the comment behaviour the handlers depend on. It is
// satisfied by *services.CommentService.
type CommentService interface {
	ListComments(taskID string) (*models.ListCommentsResponse, error)
	AddComment(taskID string, req models.CreateCommentRequest) (*models.Comment, error)
	DeleteComment(taskID, commentID string) error
}
