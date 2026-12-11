package services_test

import (
	"context"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/audit"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWithAuditStoreInjectsCustomStore(t *testing.T) {
	store := audit.NewMemoryStore()
	svc := services.NewTaskService(services.WithAuditStore(store))
	assert.Same(t, store, svc.AuditStore())

	ctx := audit.WithActor(context.Background(), "alice")
	task, err := svc.CreateTaskCtx(ctx, models.CreateTaskRequest{Title: "t"})
	require.NoError(t, err)

	res := store.ListByTask(task.ID, audit.Page{Limit: 10})
	require.Len(t, res.Entries, 1)
	assert.Equal(t, audit.ActionCreate, res.Entries[0].Action)
}

func TestWithAuditStoreNilKeepsDefault(t *testing.T) {
	svc := services.NewTaskService(services.WithAuditStore(nil))
	require.NotNil(t, svc.AuditStore())

	task, err := svc.CreateTaskCtx(context.Background(), models.CreateTaskRequest{Title: "t"})
	require.NoError(t, err)
	assert.Equal(t, 1, svc.AuditStore().ListByTask(task.ID, audit.Page{Limit: 10}).Total)
}
