package services

import (
	"context"
	"sync"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/actor"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
	"github.com/google/uuid"
)

// AuditService is an in-memory, append-only store of task audit entries.
// Entries are never modified or removed, so they outlive deleted tasks. Memory
// grows with the number of mutations (a documented limit of the in-memory design).
//
// Lock order: TaskService.mu is always acquired before AuditService.mu; the
// AuditService never calls back into the TaskService.
type AuditService struct {
	mu      sync.RWMutex
	entries map[string][]models.AuditEntry // taskID -> entries in append order
}

// NewAuditService creates an empty audit service.
func NewAuditService() *AuditService {
	return &AuditService{entries: make(map[string][]models.AuditEntry)}
}

// Append records an entry for taskID. Actor and request ID are taken from ctx.
// It returns a copy of the stored entry.
func (s *AuditService) Append(ctx context.Context, taskID string, action models.AuditAction, changes []models.FieldChange) models.AuditEntry {
	if changes == nil {
		changes = []models.FieldChange{}
	}
	entry := models.AuditEntry{
		ID:        uuid.New().String(),
		TaskID:    taskID,
		Action:    action,
		Actor:     actor.FromContext(ctx),
		RequestID: logging.RequestIDFromContext(ctx),
		Changes:   changes,
		Timestamp: time.Now().UTC(),
	}

	s.mu.Lock()
	s.entries[taskID] = append(s.entries[taskID], entry)
	s.mu.Unlock()

	logging.FromContext(ctx).Info("audit entry recorded",
		"audit_id", entry.ID,
		"task_id", taskID,
		"action", string(action),
		"actor", entry.Actor,
		"changed_fields", len(changes),
	)
	return entry
}

// Has reports whether any entry exists for taskID.
func (s *AuditService) Has(taskID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.entries[taskID]) > 0
}

// List returns a page of entries for taskID in append (chronological) order.
func (s *AuditService) List(ctx context.Context, taskID string, query models.ListAuditQuery) (*models.ListAuditResponse, error) {
	s.mu.RLock()
	stored := s.entries[taskID]
	all := make([]models.AuditEntry, len(stored))
	copy(all, stored)
	s.mu.RUnlock()

	page, err := pagination.Paginate(all, query.PageSize, query.PageToken, pagination.Fingerprint("audit", taskID),
		func(e models.AuditEntry) string { return e.ID })
	if err != nil {
		logging.FromContext(ctx).Warn("audit list rejected", "task_id", taskID, "error", err)
		return nil, err
	}

	logging.FromContext(ctx).Debug("audit entries listed", "task_id", taskID, "total", page.Total, "returned", len(page.Items))
	return &models.ListAuditResponse{
		Entries:       page.Items,
		Total:         page.Total,
		NextPageToken: page.NextToken,
	}, nil
}
