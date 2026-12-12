package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type vcase struct {
	name   string
	body   string
	status int
	field  string // expected field of first detail ("" when success)
	msg    string // substring of message
}

func quoteTags(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fmt.Sprintf(`"t%d"`, i)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func runCases(t *testing.T, method, path string, cases []vcase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := newTestRouter()
			p := path
			if strings.Contains(p, "{id}") {
				task := mustCreate(t, r, `{"title":"seed"}`)
				p = strings.ReplaceAll(p, "{id}", task.ID)
			}
			w := doRequest(r, method, p, tc.body)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.field == "" {
				return
			}
			e := decode[struct {
				Error struct {
					Code    string                    `json:"code"`
					Message string                    `json:"message"`
					Details []models.ValidationDetail `json:"details"`
				} `json:"error"`
			}](t, w)
			assert.Equal(t, "VALIDATION_ERROR", e.Error.Code)
			require.NotEmpty(t, e.Error.Details, w.Body.String())
			assert.Equal(t, tc.field, e.Error.Details[0].Field)
			assert.Contains(t, e.Error.Details[0].Message, tc.msg)
		})
	}
}

func createCases() []vcase {
	return []vcase{
		{"minimal ok", `{"title":"a"}`, 201, "", ""},
		{"title 1", `{"title":"a"}`, 201, "", ""},
		{"title 200", `{"title":"` + repeat("a", 200) + `"}`, 201, "", ""},
		{"title 201", `{"title":"` + repeat("a", 201) + `"}`, 400, "title", "at most 200"},
		{"title empty", `{"title":""}`, 400, "title", "required"},
		{"title missing", `{}`, 400, "title", "required"},
		{"title blank", `{"title":"   "}`, 400, "title", "blank"},
		{"title wrong type", `{"title":5}`, 400, "title", "string"},
		{"description 2000", `{"title":"a","description":"` + repeat("d", 2000) + `"}`, 201, "", ""},
		{"description 2001", `{"title":"a","description":"` + repeat("d", 2001) + `"}`, 400, "description", "at most 2000"},
		{"priority ok", `{"title":"a","priority":"critical"}`, 201, "", ""},
		{"priority bad", `{"title":"a","priority":"urgent"}`, 400, "priority", "one of: low, medium, high, critical"},
		{"priority wrong type", `{"title":"a","priority":1}`, 400, "priority", "string"},
		{"tags 0", `{"title":"a","tags":[]}`, 201, "", ""},
		{"tags 20", `{"title":"a","tags":` + quoteTags(20) + `}`, 201, "", ""},
		{"tags 21", `{"title":"a","tags":` + quoteTags(21) + `}`, 400, "tags", "at most 20 items"},
		{"tag 50", `{"title":"a","tags":["` + repeat("t", 50) + `"]}`, 201, "", ""},
		{"tag 51", `{"title":"a","tags":["` + repeat("t", 51) + `"]}`, 400, "tags[0]", "at most 50"},
		{"tag blank", `{"title":"a","tags":["ok"," "]}`, 400, "tags[1]", "blank"},
		{"tags wrong type", `{"title":"a","tags":"x"}`, 400, "tags", "array"},
		{"assigned_to 100", `{"title":"a","assigned_to":"` + repeat("u", 100) + `"}`, 201, "", ""},
		{"assigned_to 101", `{"title":"a","assigned_to":"` + repeat("u", 101) + `"}`, 400, "assigned_to", "at most 100"},
		{"assigned_to blank", `{"title":"a","assigned_to":"  "}`, 400, "assigned_to", "blank"},
		{"due_date ok", `{"title":"a","due_date":"2030-05-06T07:08:09Z"}`, 201, "", ""},
		{"due_date bad format", `{"title":"a","due_date":"tomorrow"}`, 400, "body", ""},
		{"due_date wrong type", `{"title":"a","due_date":12}`, 400, "body", "invalid value"},
		{"due_date zero", `{"title":"a","due_date":"0001-01-01T00:00:00Z"}`, 400, "due_date", "valid date"},
		{"unknown field", `{"title":"a","bogus":1}`, 400, "bogus", "not a recognized"},
		{"status not accepted on create", `{"title":"a","status":"completed"}`, 400, "status", "not a recognized"},
		{"malformed", `{"title":`, 400, "body", "valid JSON"},
		{"not json", `hello`, 400, "body", "valid JSON"},
		{"empty body", ``, 400, "body", "required"},
		{"array body", `[]`, 400, "body", ""},
		{"trailing data", `{"title":"a"} {}`, 400, "body", "single JSON"},
		{"oversize body", `{"title":"a","description":"` + repeat("x", maxBodyBytes+10) + `"}`, 413, "body", "must not exceed"},
	}
}

func TestValidation_CreateTask(t *testing.T) {
	runCases(t, http.MethodPost, "/api/v1/tasks", createCases())
}

func TestValidation_UpdateTask(t *testing.T) {
	cases := []vcase{
		{"empty object ok", `{}`, 200, "", ""},
		{"title 1", `{"title":"a"}`, 200, "", ""},
		{"title 200", `{"title":"` + repeat("a", 200) + `"}`, 200, "", ""},
		{"title 201", `{"title":"` + repeat("a", 201) + `"}`, 400, "title", "at most 200"},
		{"title empty", `{"title":""}`, 400, "title", ""},
		{"title blank", `{"title":"  "}`, 400, "title", ""},
		{"title wrong type", `{"title":[]}`, 400, "title", "string"},
		{"description 2001", `{"description":"` + repeat("d", 2001) + `"}`, 400, "description", "at most 2000"},
		{"description empty ok", `{"description":""}`, 200, "", ""},
		{"status ok", `{"status":"on_hold"}`, 200, "", ""},
		{"status bad", `{"status":"done"}`, 400, "status", "one of"},
		{"priority bad", `{"priority":"x"}`, 400, "priority", "one of"},
		{"tags 21", `{"tags":` + quoteTags(21) + `}`, 400, "tags", "at most 20"},
		{"tags 20", `{"tags":` + quoteTags(20) + `}`, 200, "", ""},
		{"tag 51", `{"tags":["` + repeat("t", 51) + `"]}`, 400, "tags[0]", "at most 50"},
		{"assigned_to 101", `{"assigned_to":"` + repeat("u", 101) + `"}`, 400, "assigned_to", ""},
		{"due_date zero", `{"due_date":"0001-01-01T00:00:00Z"}`, 400, "due_date", ""},
		{"unknown field", `{"id":"x"}`, 400, "id", "not a recognized"},
		{"malformed", `{`, 400, "body", "valid JSON"},
		{"oversize body", `{"description":"` + repeat("x", maxBodyBytes+10) + `"}`, 413, "body", ""},
	}
	runCases(t, http.MethodPut, "/api/v1/tasks/{id}", cases)
}

func TestValidation_PatchStatus(t *testing.T) {
	cases := []vcase{}
	for _, s := range []string{"pending", "in_progress", "completed", "cancelled", "on_hold"} {
		cases = append(cases, vcase{"ok " + s, `{"status":"` + s + `"}`, 200, "", ""})
	}
	cases = append(cases,
		vcase{"missing", `{}`, 400, "status", "required"},
		vcase{"empty", `{"status":""}`, 400, "status", "required"},
		vcase{"bad enum", `{"status":"Pending"}`, 400, "status", "one of: pending, in_progress"},
		vcase{"wrong type", `{"status":true}`, 400, "status", "string"},
		vcase{"unknown field", `{"status":"pending","x":1}`, 400, "x", "not a recognized"},
		vcase{"malformed", `{"status"`, 400, "body", "valid JSON"},
		vcase{"oversize", `{"status":"` + repeat("x", maxBodyBytes+1) + `"}`, 413, "body", ""},
	)
	runCases(t, http.MethodPatch, "/api/v1/tasks/{id}/status", cases)
}

func TestValidation_AddComment(t *testing.T) {
	cases := []vcase{
		{"ok", `{"author":"a","body":"b"}`, 201, "", ""},
		{"author 100", `{"author":"` + repeat("a", 100) + `","body":"b"}`, 201, "", ""},
		{"author 101", `{"author":"` + repeat("a", 101) + `","body":"b"}`, 400, "author", "at most 100"},
		{"author missing", `{"body":"b"}`, 400, "author", "required"},
		{"author blank", `{"author":"   ","body":"b"}`, 400, "author", ""},
		{"author padded to 101 trims ok", `{"author":" ` + repeat("a", 100) + `","body":"b"}`, 201, "", ""},
		{"body 5000", `{"author":"a","body":"` + repeat("b", 5000) + `"}`, 201, "", ""},
		{"body 5001", `{"author":"a","body":"` + repeat("b", 5001) + `"}`, 400, "body", "at most 5000"},
		{"body missing", `{"author":"a"}`, 400, "body", "required"},
		{"body blank", `{"author":"a","body":" \t "}`, 400, "body", ""},
		{"body wrong type", `{"author":"a","body":1}`, 400, "body", "string"},
		{"unknown field", `{"author":"a","body":"b","task_id":"x"}`, 400, "task_id", "not a recognized"},
		{"malformed", `{"author"`, 400, "body", "valid JSON"},
		{"oversize", `{"author":"a","body":"` + repeat("x", maxBodyBytes+1) + `"}`, 413, "body", ""},
	}
	runCases(t, http.MethodPost, "/api/v1/tasks/{id}/comments", cases)
}

func TestValidation_CommentTrimmed(t *testing.T) {
	r, _ := newTestRouter()
	task := mustCreate(t, r, `{"title":"x"}`)
	w := doRequest(r, http.MethodPost, "/api/v1/tasks/"+task.ID+"/comments", `{"author":"  Ann ","body":"\n hi \n"}`)
	require.Equal(t, 201, w.Code)
	c := decode[models.Comment](t, w)
	assert.Equal(t, "Ann", c.Author)
	assert.Equal(t, "hi", c.Body)
}

func TestValidation_ListQuery(t *testing.T) {
	cases := []struct {
		name   string
		query  string
		status int
		field  string
		msg    string
	}{
		{"none", "", 200, "", ""},
		{"page_size 1", "page_size=1", 200, "", ""},
		{"page_size 100", "page_size=100", 200, "", ""},
		{"page_size 0", "page_size=0", 400, "page_size", "at least 1"},
		{"page_size 101", "page_size=101", 400, "page_size", "at most 100"},
		{"page_size -1", "page_size=-1", 400, "page_size", "at least 1"},
		{"page_size text", "page_size=abc", 400, "page_size", "integer"},
		{"page_size empty", "page_size=", 400, "page_size", "integer"},
		{"page_token 0", "page_token=0", 200, "", ""},
		{"page_token large", "page_token=999", 200, "", ""},
		{"page_token negative", "page_token=-1", 400, "page_token", "non-negative"},
		{"page_token text", "page_token=abc", 400, "page_token", "non-negative"},
		{"status ok", "status=on_hold", 200, "", ""},
		{"status bad", "status=done", 400, "status", "one of"},
		{"sort ok", "sort_order=due_date_desc", 200, "", ""},
		{"sort bad", "sort_order=name_asc", 400, "sort_order", "one of"},
		{"tags ok", "tags=a,b", 200, "", ""},
		{"tags empty element", "tags=a,,b", 400, "tags", "comma-separated"},
		{"tags trailing comma", "tags=a,", 400, "tags", "comma-separated"},
		{"tags 20", "tags=" + strings.TrimSuffix(strings.Repeat("t,", 20), ","), 200, "", ""},
		{"tags 21", "tags=" + strings.TrimSuffix(strings.Repeat("t,", 21), ","), 400, "tags", "comma-separated"},
		{"tag 50", "tags=" + repeat("t", 50), 200, "", ""},
		{"tag 51", "tags=" + repeat("t", 51), 400, "tags", "comma-separated"},
		{"assigned_to 101", "assigned_to=" + repeat("u", 101), 400, "assigned_to", "at most 100"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := newTestRouter()
			w := doRequest(r, http.MethodGet, "/api/v1/tasks?"+tc.query, "")
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.field != "" {
				e := decode[models.ErrorResponse](t, w)
				assert.Equal(t, "VALIDATION_ERROR", e.Error.Code)
				assert.Contains(t, w.Body.String(), `"field":"`+tc.field+`"`)
				assert.Contains(t, w.Body.String(), tc.msg)
			}
		})
	}
}

func TestValidation_SearchQuery(t *testing.T) {
	cases := []struct {
		name, query string
		status      int
		field       string
	}{
		{"ok", "q=a", 200, ""},
		{"q 200", "q=" + repeat("a", 200), 200, "q"},
		{"q 201", "q=" + repeat("a", 201), 400, "q"},
		{"missing", "", 400, "q"},
		{"empty", "q=", 400, "q"},
		{"blank", "q=%20%20", 400, "q"},
		{"page_size 1", "q=a&page_size=1", 200, ""},
		{"page_size 100", "q=a&page_size=100", 200, ""},
		{"page_size 0", "q=a&page_size=0", 400, "page_size"},
		{"page_size 101", "q=a&page_size=101", 400, "page_size"},
		{"page_size text", "q=a&page_size=x", 400, "page_size"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := newTestRouter()
			w := doRequest(r, http.MethodGet, "/api/v1/tasks/search?"+tc.query, "")
			if tc.name == "q 200" {
				assert.Equal(t, 200, w.Code)
				return
			}
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.status == 400 {
				assert.Contains(t, w.Body.String(), `"field":"`+tc.field+`"`)
				assert.Equal(t, "VALIDATION_ERROR", decode[models.ErrorResponse](t, w).Error.Code)
			}
		})
	}
}

func TestValidation_BadUUIDs(t *testing.T) {
	r, _ := newTestRouter()
	bad := []string{"abc", "123", "11111111111141118111111111111111", "{11111111-1111-4111-8111-111111111111}", "urn:uuid:11111111-1111-4111-8111-111111111111", "g1111111-1111-4111-8111-111111111111"}
	type route struct{ method, tmpl, body, field string }
	routes := []route{
		{"GET", "/api/v1/tasks/%s", "", "id"},
		{"PUT", "/api/v1/tasks/%s", `{"title":"x"}`, "id"},
		{"PATCH", "/api/v1/tasks/%s/status", `{"status":"pending"}`, "id"},
		{"DELETE", "/api/v1/tasks/%s", "", "id"},
		{"GET", "/api/v1/tasks/%s/comments", "", "id"},
		{"POST", "/api/v1/tasks/%s/comments", `{"author":"a","body":"b"}`, "id"},
		{"DELETE", "/api/v1/tasks/%s/comments/" + missingID, "", "id"},
	}
	for _, b := range bad {
		for _, rt := range routes {
			w := doRequest(r, rt.method, fmt.Sprintf(rt.tmpl, b), rt.body)
			assert.Equal(t, 400, w.Code, "%s %s", rt.method, fmt.Sprintf(rt.tmpl, b))
			assert.Contains(t, w.Body.String(), `"field":"id"`)
		}
		task := mustCreate(t, r, `{"title":"x"}`)
		w := doRequest(r, "DELETE", "/api/v1/tasks/"+task.ID+"/comments/"+b, "")
		assert.Equal(t, 400, w.Code)
		assert.Contains(t, w.Body.String(), `"field":"commentId"`)
	}
	// uppercase UUIDs are well-formed and simply not found
	w := doRequest(r, "GET", "/api/v1/tasks/AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA", "")
	assert.Equal(t, 404, w.Code)
}
