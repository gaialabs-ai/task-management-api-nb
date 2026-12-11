package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/audit"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func doReq(r *gin.Engine, method, path, body, actor string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if actor != "" {
		req.Header.Set("X-Actor", actor)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

type auditResp struct {
	Entries []audit.Entry `json:"entries"`
	Total   int           `json:"total_count"`
	Offset  int           `json:"offset"`
	Limit   int           `json:"limit"`
}

func getAudit(t *testing.T, r *gin.Engine, path string) auditResp {
	t.Helper()
	w := doReq(r, "GET", path, "", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var out auditResp
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return out
}

func createAuditTask(t *testing.T, r *gin.Engine, actor string) string {
	t.Helper()
	w := doReq(r, "POST", "/api/v1/tasks", `{"title":"A","priority":"low"}`, actor)
	require.Equal(t, http.StatusCreated, w.Code)
	var m map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &m))
	return m["id"].(string)
}

func TestAudit_SeedDataNotRecorded(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	assert.Equal(t, 0, getAudit(t, r, "/api/v1/audit").Total)
}

func TestAudit_EntryPerMutationWithActorAndValues(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	id := createAuditTask(t, r, "alice")

	require.Equal(t, 200, doReq(r, "PUT", "/api/v1/tasks/"+id, `{"title":"B","priority":"high"}`, "bob").Code)
	require.Equal(t, 200, doReq(r, "PATCH", "/api/v1/tasks/"+id+"/status", `{"status":"completed"}`, "carol").Code)
	require.Equal(t, 204, doReq(r, "DELETE", "/api/v1/tasks/"+id, "", "").Code)

	got := getAudit(t, r, "/api/v1/tasks/"+id+"/audit")
	require.Equal(t, 4, got.Total)
	e := got.Entries

	assert.Equal(t, audit.ActionCreate, e[0].Action)
	assert.Equal(t, "alice", e[0].Actor)
	assert.Equal(t, audit.ActionUpdate, e[1].Action)
	assert.Equal(t, "bob", e[1].Actor)
	assert.Equal(t, audit.ActionStatusChange, e[2].Action)
	assert.Equal(t, "carol", e[2].Actor)
	assert.Equal(t, audit.ActionDelete, e[3].Action)
	assert.Equal(t, audit.DefaultActor, e[3].Actor)

	changes := func(en audit.Entry) map[string]audit.Change {
		m := map[string]audit.Change{}
		for _, c := range en.Changes {
			m[c.Field] = c
		}
		return m
	}
	c := changes(e[0])
	assert.Nil(t, c["title"].Old)
	assert.Equal(t, "A", c["title"].New)

	u := changes(e[1])
	assert.Len(t, u, 2)
	assert.Equal(t, audit.Change{Field: "title", Old: "A", New: "B"}, u["title"])
	assert.Equal(t, audit.Change{Field: "priority", Old: "low", New: "high"}, u["priority"])

	s := changes(e[2])
	assert.Equal(t, "pending", s["status"].Old)
	assert.Equal(t, "completed", s["status"].New)
	assert.Contains(t, s, "completed_at")

	d := changes(e[3])
	assert.Equal(t, "B", d["title"].Old)
	assert.Nil(t, d["title"].New)

	// global trail contains the same entries
	assert.Equal(t, 4, getAudit(t, r, "/api/v1/audit").Total)
}

func TestAudit_FailedMutationsNotRecorded(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	assert.Equal(t, 404, doReq(r, "PUT", "/api/v1/tasks/missing", `{"title":"x"}`, "a").Code)
	assert.Equal(t, 404, doReq(r, "DELETE", "/api/v1/tasks/missing", "", "a").Code)
	assert.Equal(t, 400, doReq(r, "POST", "/api/v1/tasks", `{"title":"x","priority":"bogus"}`, "a").Code)
	assert.Equal(t, 0, getAudit(t, r, "/api/v1/audit").Total)
}

func TestAudit_Paging(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	for i := 0; i < 5; i++ {
		createAuditTask(t, r, "a")
	}
	p := getAudit(t, r, "/api/v1/audit?limit=2&offset=1")
	assert.Equal(t, 5, p.Total)
	assert.Len(t, p.Entries, 2)
	assert.Equal(t, int64(2), p.Entries[0].ID)
	assert.Equal(t, 1, p.Offset)
	assert.Equal(t, 2, p.Limit)

	assert.Equal(t, 400, doReq(r, "GET", "/api/v1/audit?limit=0", "", "").Code)
	assert.Equal(t, 400, doReq(r, "GET", "/api/v1/audit?offset=-1", "", "").Code)
	assert.Equal(t, 400, doReq(r, "GET", "/api/v1/tasks/x/audit?limit=abc", "", "").Code)
	assert.Equal(t, 200, getAudit(t, r, "/api/v1/audit?limit=9999").Limit)
}

func TestAudit_ConcurrentMutations(t *testing.T) {
	r, svc := testutil.NewRouter(t)
	const n = 40
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := createAuditTask(t, r, fmt.Sprintf("actor-%d", i))
			doReq(r, "PUT", "/api/v1/tasks/"+id, `{"title":"x"}`, "u")
			doReq(r, "GET", "/api/v1/audit", "", "")
		}(i)
	}
	wg.Wait()
	assert.Equal(t, 2*n, svc.AuditStore().List(audit.Page{}).Total)
}
