package services_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/audit"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func auditCtx(actor, reqID string) context.Context {
	ctx := audit.WithActor(context.Background(), actor)
	return logging.WithRequestID(ctx, reqID)
}

func allEvents(t *testing.T, store audit.AuditStore) []audit.Event {
	t.Helper()
	var out []audit.Event
	token := ""
	for i := 0; i < 1000; i++ {
		resp, err := store.List(audit.Filter{}, 100, token)
		require.NoError(t, err)
		out = append(out, resp.Events...)
		if resp.NextPageToken == "" {
			return out
		}
		token = resp.NextPageToken
	}
	t.Fatal("pagination did not terminate")
	return nil
}

func changeMap(e audit.Event) map[string]audit.Change {
	m := map[string]audit.Change{}
	for _, c := range e.Changes {
		m[c.Field] = c
	}
	return m
}

func fieldNames(e audit.Event) []string {
	var out []string
	for _, c := range e.Changes {
		out = append(out, c.Field)
	}
	return out
}

// newAuditedService returns a service whose store is empty and whose tasks are
// the two seeded samples (no events, as seeding precedes the store).
func newAuditedService(t *testing.T) (*services.TaskService, *audit.MemoryStore) {
	t.Helper()
	store := audit.NewMemoryStore()
	return services.NewTaskService(services.WithAuditStore(store)), store
}

type failingStore struct {
	err   error
	calls int
	mu    sync.Mutex
}

func (f *failingStore) Append(audit.Event) (audit.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return audit.Event{}, f.err
}
func (f *failingStore) List(audit.Filter, int, string) (*audit.ListResponse, error) {
	return &audit.ListResponse{Events: []audit.Event{}}, nil
}
func (f *failingStore) ListByTask(string, audit.Filter, int, string) (*audit.ListResponse, error) {
	return &audit.ListResponse{Events: []audit.Event{}}, nil
}

// ---------------------------------------------------------------------------
// Seeding and store injection
// ---------------------------------------------------------------------------

func TestAudit_SampleSeedDataProducesNoEvents(t *testing.T) {
	s := services.NewTaskService()
	require.NotNil(t, s.AuditStore())
	assert.Empty(t, allEvents(t, s.AuditStore()))
	list, err := s.ListTasks(context.Background(), models.ListTasksQuery{PageSize: 100})
	require.NoError(t, err)
	assert.Equal(t, 2, list.TotalCount)

	s2, store := newAuditedService(t)
	assert.Empty(t, allEvents(t, store))
	list, err = s2.ListTasks(context.Background(), models.ListTasksQuery{PageSize: 100})
	require.NoError(t, err)
	assert.Equal(t, 2, list.TotalCount)
}

func TestAudit_DefaultStoreIsPerService(t *testing.T) {
	a, b := services.NewTaskService(), services.NewTaskService()
	assert.NotSame(t, a.AuditStore(), b.AuditStore())
	_, err := a.CreateTask(context.Background(), models.CreateTaskRequest{Title: "x"})
	require.NoError(t, err)
	assert.Len(t, allEvents(t, a.AuditStore()), 1)
	assert.Empty(t, allEvents(t, b.AuditStore()))
}

func TestAudit_WithAuditStoreInjectsCustomStore(t *testing.T) {
	store := audit.NewMemoryStore()
	s := services.NewTaskService(services.WithAuditStore(store))
	assert.Same(t, store, s.AuditStore())

	task, err := s.CreateTask(context.Background(), models.CreateTaskRequest{Title: "x"})
	require.NoError(t, err)
	events := allEvents(t, store)
	require.Len(t, events, 1)
	assert.Equal(t, task.ID, events[0].TaskID)
}

func TestAudit_FailingStoreFailsCreateAndLeavesStateUnchanged(t *testing.T) {
	boom := errors.New("boom")
	fs := &failingStore{err: boom}
	s := services.NewTaskService(services.WithAuditStore(fs))

	_, err := s.CreateTask(context.Background(), models.CreateTaskRequest{Title: "x"})
	require.Error(t, err)
	assert.ErrorIs(t, err, boom)
	assert.Equal(t, 1, fs.calls)

	list, err := s.ListTasks(context.Background(), models.ListTasksQuery{PageSize: 100})
	require.NoError(t, err)
	assert.Equal(t, 2, list.TotalCount, "only seeded tasks remain")
	for _, task := range list.Tasks {
		assert.NotEqual(t, "x", task.Title)
	}
}

func TestAudit_FailingStoreFailsUpdateStatusAndDeleteLeavesStateUnchanged(t *testing.T) {
	boom := errors.New("boom")
	fs := &failingStore{err: boom}
	s := services.NewTaskService(services.WithAuditStore(fs))
	ctx := context.Background()
	list, err := s.ListTasks(ctx, models.ListTasksQuery{PageSize: 100})
	require.NoError(t, err)
	before := list.Tasks[0]

	title := "changed"
	_, err = s.UpdateTask(ctx, before.ID, models.UpdateTaskRequest{Title: &title})
	assert.ErrorIs(t, err, boom)

	_, err = s.UpdateTaskStatus(ctx, before.ID, models.TaskStatusCompleted)
	assert.ErrorIs(t, err, boom)

	assert.ErrorIs(t, s.DeleteTask(ctx, before.ID), boom)

	after, err := s.GetTask(ctx, before.ID)
	require.NoError(t, err)
	assert.Equal(t, before.Title, after.Title)
	assert.Equal(t, before.Status, after.Status)
	assert.Nil(t, after.CompletedAt)
	assert.True(t, before.UpdatedAt.Equal(after.UpdatedAt), "UpdatedAt untouched")
	assert.Equal(t, 3, fs.calls)
}

// ---------------------------------------------------------------------------
// Create
// ---------------------------------------------------------------------------

func TestAudit_CreateRecordsOneEventWithAllFields(t *testing.T) {
	s, store := newAuditedService(t)
	due := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	assignee := "bob"
	before := time.Now()
	task, err := s.CreateTask(auditCtx("alice", "req-create"), models.CreateTaskRequest{
		Title: "Write tests", Description: "secret description", Priority: models.TaskPriorityHigh,
		Tags: []string{"a", "b"}, AssignedTo: &assignee, DueDate: &due,
	})
	require.NoError(t, err)

	events := allEvents(t, store)
	require.Len(t, events, 1)
	e := events[0]
	assert.Equal(t, audit.ActionTaskCreated, e.Action)
	assert.Equal(t, task.ID, e.TaskID)
	assert.Equal(t, "alice", e.Actor)
	assert.Equal(t, "req-create", e.RequestID)
	assert.NotEmpty(t, e.ID)
	assert.Equal(t, int64(1), e.Sequence)
	assert.False(t, e.Timestamp.Before(before.Add(-time.Second)))
	assert.WithinDuration(t, time.Now(), e.Timestamp, 5*time.Second)

	assert.Equal(t, []string{"title", "description", "status", "priority", "tags", "assigned_to", "due_date", "completed_at"}, fieldNames(e))
	for _, c := range e.Changes {
		assert.Nil(t, c.Old, c.Field)
	}
	m := changeMap(e)
	assert.Equal(t, "Write tests", m["title"].New)
	assert.Equal(t, "secret description", m["description"].New, "description stored verbatim")
	assert.Equal(t, "pending", m["status"].New)
	assert.Equal(t, "high", m["priority"].New)
	assert.Equal(t, []string{"a", "b"}, m["tags"].New)
	assert.Equal(t, "bob", m["assigned_to"].New)
	assert.Equal(t, due, m["due_date"].New)
	assert.Nil(t, m["completed_at"].New)
}

func TestAudit_CreateDefaultsAreRecorded(t *testing.T) {
	s, store := newAuditedService(t)
	_, err := s.CreateTask(context.Background(), models.CreateTaskRequest{Title: "min"})
	require.NoError(t, err)
	e := allEvents(t, store)[0]
	m := changeMap(e)
	assert.Equal(t, "medium", m["priority"].New, "defaulted priority")
	assert.Equal(t, []string{}, m["tags"].New, "nil tags recorded as empty list")
	assert.Nil(t, m["assigned_to"].New)
	assert.Nil(t, m["due_date"].New)
	assert.Equal(t, "", m["description"].New)
}

func TestAudit_NoContextValuesUsesDefaultsAndEmptyRequestID(t *testing.T) {
	s, store := newAuditedService(t)
	_, err := s.CreateTask(context.Background(), models.CreateTaskRequest{Title: "x"})
	require.NoError(t, err)
	e := allEvents(t, store)[0]
	assert.Equal(t, audit.DefaultActor, e.Actor)
	assert.Equal(t, "", e.RequestID)
}

func TestAudit_CreateChangesAreIndependentOfCallerTags(t *testing.T) {
	s, store := newAuditedService(t)
	tags := []string{"a"}
	_, err := s.CreateTask(context.Background(), models.CreateTaskRequest{Title: "x", Tags: tags})
	require.NoError(t, err)
	tags[0] = "mutated"
	assert.Equal(t, []string{"a"}, changeMap(allEvents(t, store)[0])["tags"].New)
}

func TestAudit_CreateInvalidPriorityRecordsNothing(t *testing.T) {
	s, store := newAuditedService(t)
	_, err := s.CreateTask(auditCtx("alice", "r"), models.CreateTaskRequest{Title: "x", Priority: "urgent"})
	require.Error(t, err)
	assert.Empty(t, allEvents(t, store))
	list, err := s.ListTasks(context.Background(), models.ListTasksQuery{PageSize: 100})
	require.NoError(t, err)
	assert.Equal(t, 2, list.TotalCount)
}

// ---------------------------------------------------------------------------
// Update
// ---------------------------------------------------------------------------

func createOne(t *testing.T, s *services.TaskService, req models.CreateTaskRequest) *models.Task {
	t.Helper()
	task, err := s.CreateTask(context.Background(), req)
	require.NoError(t, err)
	c := *task
	return &c
}

func TestAudit_UpdateRecordsOnlyChangedFields(t *testing.T) {
	s, store := newAuditedService(t)
	task := createOne(t, s, models.CreateTaskRequest{Title: "old", Description: "d", Priority: models.TaskPriorityLow, Tags: []string{"x"}})

	newTitle := "new"
	newPrio := models.TaskPriorityCritical
	_, err := s.UpdateTask(auditCtx("bob", "req-upd"), task.ID, models.UpdateTaskRequest{
		Title: &newTitle, Priority: &newPrio, Tags: []string{"x", "y"},
	})
	require.NoError(t, err)

	events := allEvents(t, store)
	require.Len(t, events, 2)
	e := events[1]
	assert.Equal(t, audit.ActionTaskUpdated, e.Action)
	assert.Equal(t, task.ID, e.TaskID)
	assert.Equal(t, "bob", e.Actor)
	assert.Equal(t, "req-upd", e.RequestID)
	assert.Equal(t, []string{"title", "priority", "tags"}, fieldNames(e))
	m := changeMap(e)
	assert.Equal(t, audit.Change{Field: "title", Old: "old", New: "new"}, m["title"])
	assert.Equal(t, audit.Change{Field: "priority", Old: "low", New: "critical"}, m["priority"])
	assert.Equal(t, audit.Change{Field: "tags", Old: []string{"x"}, New: []string{"x", "y"}}, m["tags"])
}

func TestAudit_UpdateEachFieldIndividually(t *testing.T) {
	due := time.Date(2031, 2, 3, 0, 0, 0, 0, time.UTC)
	assignee := "carol"
	desc := "new desc"
	status := models.TaskStatusInProgress
	tests := []struct {
		name  string
		req   models.UpdateTaskRequest
		field string
		old   any
		new   any
	}{
		{"description", models.UpdateTaskRequest{Description: &desc}, "description", "d", "new desc"},
		{"status", models.UpdateTaskRequest{Status: &status}, "status", "pending", "in_progress"},
		{"assigned_to", models.UpdateTaskRequest{AssignedTo: &assignee}, "assigned_to", nil, "carol"},
		{"due_date", models.UpdateTaskRequest{DueDate: &due}, "due_date", nil, due},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, store := newAuditedService(t)
			task := createOne(t, s, models.CreateTaskRequest{Title: "t", Description: "d"})
			_, err := s.UpdateTask(context.Background(), task.ID, tt.req)
			require.NoError(t, err)
			e := allEvents(t, store)[1]
			require.Len(t, e.Changes, 1, "%v", e.Changes)
			assert.Equal(t, audit.Change{Field: tt.field, Old: tt.old, New: tt.new}, e.Changes[0])
		})
	}
}

func TestAudit_UpdateToCompletedRecordsCompletedAt(t *testing.T) {
	s, store := newAuditedService(t)
	task := createOne(t, s, models.CreateTaskRequest{Title: "t"})
	status := models.TaskStatusCompleted
	updated, err := s.UpdateTask(context.Background(), task.ID, models.UpdateTaskRequest{Status: &status})
	require.NoError(t, err)
	e := allEvents(t, store)[1]
	assert.Equal(t, []string{"status", "completed_at"}, fieldNames(e))
	m := changeMap(e)
	assert.Equal(t, "pending", m["status"].Old)
	assert.Equal(t, "completed", m["status"].New)
	assert.Nil(t, m["completed_at"].Old)
	require.NotNil(t, updated.CompletedAt)
	assert.True(t, updated.CompletedAt.Equal(m["completed_at"].New.(time.Time)))
}

func TestAudit_UpdateWithNoEffectiveChangeStillRecordsOneEventWithEmptyChanges(t *testing.T) {
	s, store := newAuditedService(t)
	task := createOne(t, s, models.CreateTaskRequest{Title: "same"})
	same := "same"
	_, err := s.UpdateTask(context.Background(), task.ID, models.UpdateTaskRequest{Title: &same})
	require.NoError(t, err)
	events := allEvents(t, store)
	require.Len(t, events, 2)
	assert.Equal(t, audit.ActionTaskUpdated, events[1].Action)
	assert.NotNil(t, events[1].Changes)
	assert.Empty(t, events[1].Changes)
}

func TestAudit_UpdateFailuresRecordNothingAndLeaveTaskUntouched(t *testing.T) {
	badStatus := models.TaskStatus("bogus")
	badPrio := models.TaskPriority("urgent")
	title := "changed"
	tests := []struct {
		name string
		id   func(*models.Task) string
		req  models.UpdateTaskRequest
	}{
		{"invalid status", func(t *models.Task) string { return t.ID }, models.UpdateTaskRequest{Title: &title, Status: &badStatus}},
		{"invalid priority", func(t *models.Task) string { return t.ID }, models.UpdateTaskRequest{Title: &title, Priority: &badPrio}},
		{"not found", func(*models.Task) string { return "missing" }, models.UpdateTaskRequest{Title: &title}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, store := newAuditedService(t)
			task := createOne(t, s, models.CreateTaskRequest{Title: "orig", Description: "d", Tags: []string{"k"}})
			_, err := s.UpdateTask(auditCtx("x", "r"), tt.id(task), tt.req)
			require.Error(t, err)

			assert.Len(t, allEvents(t, store), 1, "only the create event")
			got, err := s.GetTask(context.Background(), task.ID)
			require.NoError(t, err)
			assert.Equal(t, "orig", got.Title, "failed update must not partially apply")
			assert.Equal(t, models.TaskStatusPending, got.Status)
			assert.Equal(t, models.TaskPriorityMedium, got.Priority)
			assert.Nil(t, got.CompletedAt)
			assert.True(t, task.UpdatedAt.Equal(got.UpdatedAt))
		})
	}
}

// ---------------------------------------------------------------------------
// UpdateTaskStatus
// ---------------------------------------------------------------------------

func TestAudit_UpdateTaskStatusRecordsStatusChanged(t *testing.T) {
	s, store := newAuditedService(t)
	task := createOne(t, s, models.CreateTaskRequest{Title: "t"})
	_, err := s.UpdateTaskStatus(auditCtx("dave", "req-st"), task.ID, models.TaskStatusInProgress)
	require.NoError(t, err)

	events := allEvents(t, store)
	require.Len(t, events, 2)
	e := events[1]
	assert.Equal(t, audit.ActionTaskStatusChanged, e.Action)
	assert.Equal(t, "dave", e.Actor)
	assert.Equal(t, "req-st", e.RequestID)
	assert.Equal(t, task.ID, e.TaskID)
	assert.Equal(t, []audit.Change{{Field: "status", Old: "pending", New: "in_progress"}}, e.Changes)

	_, err = s.UpdateTaskStatus(auditCtx("dave", "req-st2"), task.ID, models.TaskStatusCompleted)
	require.NoError(t, err)
	e = allEvents(t, store)[2]
	assert.Equal(t, audit.ActionTaskStatusChanged, e.Action)
	assert.Equal(t, []string{"status", "completed_at"}, fieldNames(e))
}

func TestAudit_UpdateTaskStatusFailuresRecordNothing(t *testing.T) {
	s, store := newAuditedService(t)
	task := createOne(t, s, models.CreateTaskRequest{Title: "t"})

	_, err := s.UpdateTaskStatus(context.Background(), task.ID, "bogus")
	require.Error(t, err)
	_, err = s.UpdateTaskStatus(context.Background(), "missing", models.TaskStatusCompleted)
	require.Error(t, err)

	assert.Len(t, allEvents(t, store), 1)
	got, err := s.GetTask(context.Background(), task.ID)
	require.NoError(t, err)
	assert.Equal(t, models.TaskStatusPending, got.Status)
}

// ---------------------------------------------------------------------------
// Delete
// ---------------------------------------------------------------------------

func TestAudit_DeleteRecordsAllOldFieldsWithNilNew(t *testing.T) {
	s, store := newAuditedService(t)
	assignee := "bob"
	due := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	task := createOne(t, s, models.CreateTaskRequest{Title: "gone", Description: "d", Priority: models.TaskPriorityLow,
		Tags: []string{"t"}, AssignedTo: &assignee, DueDate: &due})

	require.NoError(t, s.DeleteTask(auditCtx("erin", "req-del"), task.ID))

	events := allEvents(t, store)
	require.Len(t, events, 2)
	e := events[1]
	assert.Equal(t, audit.ActionTaskDeleted, e.Action)
	assert.Equal(t, task.ID, e.TaskID)
	assert.Equal(t, "erin", e.Actor)
	assert.Equal(t, "req-del", e.RequestID)
	assert.Equal(t, []string{"title", "description", "status", "priority", "tags", "assigned_to", "due_date", "completed_at"}, fieldNames(e))
	for _, c := range e.Changes {
		assert.Nil(t, c.New, c.Field)
	}
	m := changeMap(e)
	assert.Equal(t, "gone", m["title"].Old)
	assert.Equal(t, "d", m["description"].Old)
	assert.Equal(t, "pending", m["status"].Old)
	assert.Equal(t, "low", m["priority"].Old)
	assert.Equal(t, []string{"t"}, m["tags"].Old)
	assert.Equal(t, "bob", m["assigned_to"].Old)
	assert.Equal(t, due, m["due_date"].Old)
	assert.Nil(t, m["completed_at"].Old)
}

func TestAudit_DeleteSeedTaskRecordsEvent(t *testing.T) {
	s, store := newAuditedService(t)
	list, err := s.ListTasks(context.Background(), models.ListTasksQuery{PageSize: 100})
	require.NoError(t, err)
	require.NoError(t, s.DeleteTask(context.Background(), list.Tasks[0].ID))
	events := allEvents(t, store)
	require.Len(t, events, 1)
	assert.Equal(t, audit.ActionTaskDeleted, events[0].Action)
}

func TestAudit_DeleteMissingRecordsNothing(t *testing.T) {
	s, store := newAuditedService(t)
	require.Error(t, s.DeleteTask(context.Background(), "missing"))
	assert.Empty(t, allEvents(t, store))
}

func TestAudit_DoubleDeleteRecordsOneEvent(t *testing.T) {
	s, store := newAuditedService(t)
	task := createOne(t, s, models.CreateTaskRequest{Title: "t"})
	require.NoError(t, s.DeleteTask(context.Background(), task.ID))
	require.Error(t, s.DeleteTask(context.Background(), task.ID))
	assert.Len(t, allEvents(t, store), 2)
}

func TestAudit_EventsSurviveDeletion(t *testing.T) {
	s, store := newAuditedService(t)
	task := createOne(t, s, models.CreateTaskRequest{Title: "t"})
	status := models.TaskStatusInProgress
	_, err := s.UpdateTask(context.Background(), task.ID, models.UpdateTaskRequest{Status: &status})
	require.NoError(t, err)
	require.NoError(t, s.DeleteTask(context.Background(), task.ID))

	_, err = s.GetTask(context.Background(), task.ID)
	require.Error(t, err)

	resp, err := store.ListByTask(task.ID, audit.Filter{}, 100, "")
	require.NoError(t, err)
	var actions []audit.Action
	for _, e := range resp.Events {
		actions = append(actions, e.Action)
	}
	assert.Equal(t, []audit.Action{audit.ActionTaskCreated, audit.ActionTaskUpdated, audit.ActionTaskDeleted}, actions)
}

// ---------------------------------------------------------------------------
// Lifecycle, reads, concurrency
// ---------------------------------------------------------------------------

func TestAudit_FullLifecycleSequence(t *testing.T) {
	s, store := newAuditedService(t)
	task, err := s.CreateTask(auditCtx("a", "1"), models.CreateTaskRequest{Title: "t"})
	require.NoError(t, err)
	title := "t2"
	_, err = s.UpdateTask(auditCtx("b", "2"), task.ID, models.UpdateTaskRequest{Title: &title})
	require.NoError(t, err)
	_, err = s.UpdateTaskStatus(auditCtx("c", "3"), task.ID, models.TaskStatusOnHold)
	require.NoError(t, err)
	require.NoError(t, s.DeleteTask(auditCtx("d", "4"), task.ID))

	events := allEvents(t, store)
	require.Len(t, events, 4)
	wantActions := []audit.Action{audit.ActionTaskCreated, audit.ActionTaskUpdated, audit.ActionTaskStatusChanged, audit.ActionTaskDeleted}
	for i, e := range events {
		assert.Equal(t, wantActions[i], e.Action)
		assert.Equal(t, string(rune('a'+i)), e.Actor)
		assert.Equal(t, fmt.Sprint(i+1), e.RequestID)
		assert.Equal(t, int64(i+1), e.Sequence)
		if i > 0 {
			assert.False(t, e.Timestamp.Before(events[i-1].Timestamp), "timestamps non-decreasing")
		}
	}
}

func TestAudit_ReadsRecordNothing(t *testing.T) {
	s, store := newAuditedService(t)
	ctx := context.Background()
	list, err := s.ListTasks(ctx, models.ListTasksQuery{PageSize: 10})
	require.NoError(t, err)
	_, err = s.GetTask(ctx, list.Tasks[0].ID)
	require.NoError(t, err)
	_ = s.GetStats(ctx)
	_, err = s.SearchTasks(ctx, models.SearchTasksQuery{Query: "go"})
	require.NoError(t, err)
	assert.Empty(t, allEvents(t, store))
}

func TestAudit_ConcurrentMutationsProduceOneEventEach(t *testing.T) {
	s, store := newAuditedService(t)
	const workers, per = 8, 10

	var wg sync.WaitGroup
	ids := make(chan string, workers*per)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < per; i++ {
				ctx := auditCtx(fmt.Sprintf("actor-%d", w), fmt.Sprintf("req-%d-%d", w, i))
				task, err := s.CreateTask(ctx, models.CreateTaskRequest{Title: fmt.Sprintf("t-%d-%d", w, i)})
				if !assert.NoError(t, err) {
					return
				}
				ids <- task.ID
				title := "renamed"
				_, err = s.UpdateTask(ctx, task.ID, models.UpdateTaskRequest{Title: &title})
				assert.NoError(t, err)
				_, err = s.UpdateTaskStatus(ctx, task.ID, models.TaskStatusInProgress)
				assert.NoError(t, err)
				assert.NoError(t, s.DeleteTask(ctx, task.ID))
			}
		}(w)
	}
	wg.Wait()
	close(ids)

	events := allEvents(t, store)
	assert.Len(t, events, workers*per*4)
	perTask := map[string][]audit.Action{}
	for _, e := range events {
		perTask[e.TaskID] = append(perTask[e.TaskID], e.Action)
	}
	assert.Len(t, perTask, workers*per)
	for id := range ids {
		assert.Equal(t, []audit.Action{audit.ActionTaskCreated, audit.ActionTaskUpdated, audit.ActionTaskStatusChanged, audit.ActionTaskDeleted}, perTask[id], id)
	}
	for i, e := range events {
		assert.Equal(t, int64(i+1), e.Sequence)
	}
}

func TestAudit_ConcurrentMutationsOnSameTaskAreAllRecorded(t *testing.T) {
	s, store := newAuditedService(t)
	task := createOne(t, s, models.CreateTaskRequest{Title: "shared"})
	const n = 40
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			title := fmt.Sprintf("title-%d", i)
			_, err := s.UpdateTask(audit.WithActor(context.Background(), "w"), task.ID, models.UpdateTaskRequest{Title: &title})
			assert.NoError(t, err)
		}(i)
	}
	wg.Wait()

	events := allEvents(t, store)
	require.Len(t, events, n+1)
	// Event order matches the order mutations were applied: each update's Old
	// title equals the previous event's New title.
	prev := "shared"
	for _, e := range events[1:] {
		c := changeMap(e)["title"]
		assert.Equal(t, prev, c.Old)
		prev = c.New.(string)
	}
	got, err := s.GetTask(context.Background(), task.ID)
	require.NoError(t, err)
	assert.Equal(t, prev, got.Title, "final state agrees with the trail")
}
