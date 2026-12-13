package services

import (
	"errors"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

func TestSentinelErrors(t *testing.T) {
	s := NewTaskService()
	cs := NewCommentService(s)

	if _, err := s.GetTask("missing"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("GetTask: %v", err)
	}
	if err := s.DeleteTask("missing"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("DeleteTask: %v", err)
	}
	if _, err := s.CreateTask(models.CreateTaskRequest{Title: "t", Priority: "bogus"}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("CreateTask priority: %v", err)
	}
	bad := models.TaskStatus("bogus")
	if _, err := s.UpdateTask("missing", models.UpdateTaskRequest{Status: &bad}); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("UpdateTask missing: %v", err)
	}
	task, _ := s.CreateTask(models.CreateTaskRequest{Title: "t"})
	if _, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Status: &bad}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("UpdateTask status: %v", err)
	}
	if _, err := cs.ListComments("missing"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("ListComments: %v", err)
	}
	if err := cs.DeleteComment(task.ID, "missing"); !errors.Is(err, ErrCommentNotFound) {
		t.Errorf("DeleteComment: %v", err)
	}
}
