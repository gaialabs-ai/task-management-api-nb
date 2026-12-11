package audit_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/audit"
	"github.com/stretchr/testify/assert"
)

func TestMemoryStore_AppendAssignsIDsAndTimestamp(t *testing.T) {
	s := audit.NewMemoryStore()
	a := s.Append(audit.Entry{TaskID: "t1", Action: audit.ActionCreate})
	b := s.Append(audit.Entry{TaskID: "t2", Action: audit.ActionDelete})
	assert.Equal(t, int64(1), a.ID)
	assert.Equal(t, int64(2), b.ID)
	assert.False(t, a.Timestamp.IsZero())
}

func TestMemoryStore_ListPagingAndFiltering(t *testing.T) {
	s := audit.NewMemoryStore()
	for i := 0; i < 5; i++ {
		s.Append(audit.Entry{TaskID: fmt.Sprintf("t%d", i%2)})
	}
	all := s.List(audit.Page{Limit: 2})
	assert.Equal(t, 5, all.Total)
	assert.Len(t, all.Entries, 2)
	assert.Equal(t, int64(1), all.Entries[0].ID)

	rest := s.List(audit.Page{Offset: 4, Limit: 10})
	assert.Len(t, rest.Entries, 1)

	beyond := s.List(audit.Page{Offset: 99})
	assert.Empty(t, beyond.Entries)
	assert.Equal(t, 5, beyond.Total)

	byTask := s.ListByTask("t0", audit.Page{})
	assert.Equal(t, 3, byTask.Total)
	assert.Len(t, byTask.Entries, 3)
	assert.Empty(t, s.ListByTask("nope", audit.Page{}).Entries)
}

func TestActorContext(t *testing.T) {
	assert.Equal(t, audit.DefaultActor, audit.ActorFrom(context.Background()))
	assert.Equal(t, "alice", audit.ActorFrom(audit.WithActor(context.Background(), "alice")))
	assert.Equal(t, audit.DefaultActor, audit.ActorFrom(audit.WithActor(context.Background(), "")))
}

func TestMemoryStore_ConcurrentAppend(t *testing.T) {
	s := audit.NewMemoryStore()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Append(audit.Entry{TaskID: "t"})
			s.List(audit.Page{})
		}()
	}
	wg.Wait()
	r := s.List(audit.Page{})
	assert.Equal(t, 50, r.Total)
	seen := map[int64]bool{}
	for _, e := range r.Entries {
		seen[e.ID] = true
	}
	assert.Len(t, seen, 50)
}
