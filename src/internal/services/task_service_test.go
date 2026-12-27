package services

import (
	"fmt"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

func newEmptyService() *TaskService {
	return &TaskService{tasks: make(map[string]*models.Task)}
}

func TestListTasksClampsPageSize(t *testing.T) {
	s := newEmptyService()
	for i := 0; i < 105; i++ {
		if _, err := s.CreateTask(models.CreateTaskRequest{Title: fmt.Sprintf("task %d", i)}); err != nil {
			t.Fatalf("CreateTask: %v", err)
		}
	}

	cases := []struct {
		pageSize  int
		wantLen   int
		wantToken string
	}{
		{pageSize: -1, wantLen: 20, wantToken: "20"},
		{pageSize: 0, wantLen: 20, wantToken: "20"},
		{pageSize: 100, wantLen: 100, wantToken: "100"},
		{pageSize: 101, wantLen: 100, wantToken: "100"},
	}
	for _, tc := range cases {
		resp, err := s.ListTasks(models.ListTasksQuery{PageSize: tc.pageSize})
		if err != nil {
			t.Fatalf("ListTasks(page_size=%d): %v", tc.pageSize, err)
		}
		if len(resp.Tasks) != tc.wantLen || resp.NextPageToken != tc.wantToken || resp.TotalCount != 105 {
			t.Errorf("ListTasks(page_size=%d): len=%d token=%q total=%d, want len=%d token=%q total=105",
				tc.pageSize, len(resp.Tasks), resp.NextPageToken, resp.TotalCount, tc.wantLen, tc.wantToken)
		}
	}
}
