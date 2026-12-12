package audit

import (
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

// ListEventsQuery holds the query parameters of the audit endpoints. Action
// accepts a comma-separated list; the time bounds accept RFC 3339 or
// YYYY-MM-DD and are inclusive (a date-only upper bound covers the whole day).
type ListEventsQuery struct {
	PageSize        int    `form:"page_size,default=20" binding:"min=1,max=100"`
	PageToken       string `form:"page_token"`
	Action          string `form:"action"`
	Actor           string `form:"actor"`
	TaskID          string `form:"task_id"`
	TimestampAfter  string `form:"timestamp_after"`
	TimestampBefore string `form:"timestamp_before"`
}

// Validate parses the query into a Filter. Failures are *models.ValidationError.
func (q ListEventsQuery) Validate() (Filter, error) {
	f := Filter{Actor: q.Actor, TaskID: q.TaskID}

	var err error
	if f.Actions, err = models.ParseEnumList("action", q.Action, Action.IsValid); err != nil {
		return Filter{}, err
	}
	if f.After, err = models.ParseFilterTime("timestamp_after", q.TimestampAfter, false); err != nil {
		return Filter{}, err
	}
	if f.Before, err = models.ParseFilterTime("timestamp_before", q.TimestampBefore, true); err != nil {
		return Filter{}, err
	}
	if f.After != nil && f.Before != nil && f.After.After(*f.Before) {
		return Filter{}, models.ValidationErrorf("timestamp_after must not be later than timestamp_before")
	}
	return f, nil
}
