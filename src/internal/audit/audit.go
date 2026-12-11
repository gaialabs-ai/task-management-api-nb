// Package audit records an append-only trail of task mutations.
//
// Memory use grows with every recorded mutation; the in-memory store is
// unbounded by design and is intended for the scope of this service.
package audit

import (
	"context"
	"sync"
	"time"
)

// Action identifies the kind of mutation an entry records.
type Action string

const (
	ActionCreate       Action = "create"
	ActionUpdate       Action = "update"
	ActionStatusChange Action = "status_change"
	ActionDelete       Action = "delete"
)

// DefaultActor is used when a request carries no actor.
const DefaultActor = "anonymous"

// Change is a single field-level difference. Old is nil for created values and
// New is nil for removed values.
type Change struct {
	Field string `json:"field"`
	Old   any    `json:"old"`
	New   any    `json:"new"`
}

// Entry is one audit trail record.
type Entry struct {
	ID        int64     `json:"id"`
	TaskID    string    `json:"task_id"`
	Action    Action    `json:"action"`
	Actor     string    `json:"actor"`
	Timestamp time.Time `json:"timestamp"`
	Changes   []Change  `json:"changes"`
}

// Page describes a window over an ordered result set.
type Page struct {
	Offset int
	Limit  int
}

// Result is one page of entries plus the total number of matching entries.
type Result struct {
	Entries []Entry `json:"entries"`
	Total   int     `json:"total_count"`
}

// Store persists audit entries. Implementations must be safe for concurrent use.
type Store interface {
	// Append assigns the entry an ID, stores it and returns the stored entry.
	Append(e Entry) Entry
	// List returns entries in insertion order (oldest first).
	List(p Page) Result
	// ListByTask returns the entries of one task in insertion order.
	ListByTask(taskID string, p Page) Result
}

// MemoryStore is a mutex-guarded in-memory Store.
type MemoryStore struct {
	mu      sync.RWMutex
	entries []Entry
}

// NewMemoryStore creates an empty in-memory store.
func NewMemoryStore() *MemoryStore { return &MemoryStore{} }

// Append implements Store.
func (s *MemoryStore) Append(e Entry) Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	e.ID = int64(len(s.entries) + 1)
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now().UTC()
	}
	s.entries = append(s.entries, e)
	return e
}

// List implements Store.
func (s *MemoryStore) List(p Page) Result {
	return s.collect(func(Entry) bool { return true }, p)
}

// ListByTask implements Store.
func (s *MemoryStore) ListByTask(taskID string, p Page) Result {
	return s.collect(func(e Entry) bool { return e.TaskID == taskID }, p)
}

func (s *MemoryStore) collect(match func(Entry) bool, p Page) Result {
	s.mu.RLock()
	defer s.mu.RUnlock()

	matched := make([]Entry, 0)
	for _, e := range s.entries {
		if match(e) {
			matched = append(matched, e)
		}
	}
	total := len(matched)
	if p.Offset < 0 {
		p.Offset = 0
	}
	if p.Offset > total {
		p.Offset = total
	}
	end := total
	if p.Limit > 0 && p.Offset+p.Limit < total {
		end = p.Offset + p.Limit
	}
	return Result{Entries: matched[p.Offset:end], Total: total}
}

type actorKey struct{}

// WithActor returns a context carrying the actor performing a mutation.
func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

// ActorFrom returns the actor stored in ctx, or DefaultActor.
func ActorFrom(ctx context.Context) string {
	if a, ok := ctx.Value(actorKey{}).(string); ok && a != "" {
		return a
	}
	return DefaultActor
}
