package audit

import (
	"slices"
	"sync"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
	"github.com/google/uuid"
)

// AuditStore is an append-only event log. There is deliberately no update or
// delete operation.
type AuditStore interface {
	// Append assigns the event its ID and Sequence, stores it and returns the
	// stored copy. Any ID/Sequence on the input is ignored.
	Append(e Event) (Event, error)
	// List returns a page of events matching f in append order (oldest first).
	// An invalid pageToken wraps pagination.ErrInvalidToken.
	List(f Filter, pageSize int, pageToken string) (*ListResponse, error)
	// ListByTask is List restricted to one task id (which may be deleted).
	ListByTask(taskID string, f Filter, pageSize int, pageToken string) (*ListResponse, error)
}

// eventSpec orders events by sequence (append order) with an id tie-break.
var eventSpec = pagination.Spec[Event]{
	Name: "sequence",
	Key:  func(e Event) int64 { return e.Sequence },
	ID:   func(e Event) string { return e.ID },
}

// MemoryStore is an in-memory AuditStore safe for concurrent use.
type MemoryStore struct {
	mu     sync.RWMutex
	events []Event
}

var _ AuditStore = (*MemoryStore)(nil)

// NewMemoryStore returns an empty in-memory store.
func NewMemoryStore() *MemoryStore { return &MemoryStore{} }

// Append implements AuditStore.
func (s *MemoryStore) Append(e Event) (Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	e.ID = uuid.NewString()
	e.Sequence = int64(len(s.events) + 1)
	e.Changes = cloneChanges(e.Changes)
	s.events = append(s.events, e)
	e.Changes = cloneChanges(e.Changes)
	return e, nil
}

// List implements AuditStore.
func (s *MemoryStore) List(f Filter, pageSize int, pageToken string) (*ListResponse, error) {
	s.mu.RLock()
	matched := make([]Event, 0)
	for _, e := range s.events {
		if f.Matches(e) {
			matched = append(matched, e)
		}
	}
	s.mu.RUnlock()

	page, err := pagination.Paginate(matched, eventSpec, pageSize, pageToken)
	if err != nil {
		return nil, err
	}
	events := make([]Event, 0, len(page.Items))
	for _, e := range page.Items {
		e.Changes = cloneChanges(e.Changes)
		events = append(events, e)
	}
	return &ListResponse{Events: events, NextPageToken: page.NextPageToken, TotalCount: page.TotalCount}, nil
}

// ListByTask implements AuditStore.
func (s *MemoryStore) ListByTask(taskID string, f Filter, pageSize int, pageToken string) (*ListResponse, error) {
	f.TaskID = taskID
	return s.List(f, pageSize, pageToken)
}

// cloneChanges copies the slice so callers cannot mutate stored events.
func cloneChanges(in []Change) []Change {
	if in == nil {
		return []Change{}
	}
	return slices.Clone(in)
}
