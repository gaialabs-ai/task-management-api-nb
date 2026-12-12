package services

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
)

// ListTasks returns a paginated list of tasks with optional filters. Invalid
// filters, page sizes or page tokens yield a *pagination.ValidationError.
func (s *TaskService) ListTasks(ctx context.Context, query models.ListTasksQuery) (*models.ListTasksResponse, error) {
	filter, err := parseTaskFilter(query)
	if err != nil {
		logging.FromContext(ctx).Warn("task list rejected", "error", err)
		return nil, err
	}
	pageSize, err := pagination.NormalizePageSize(query.PageSize)
	if err != nil {
		logging.FromContext(ctx).Warn("task list rejected", "error", err)
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	tasks := make([]*models.Task, 0, len(s.tasks))
	for _, task := range s.tasks {
		tasks = append(tasks, task)
	}

	tasks = filterTasks(tasks, query, filter)
	sortTasks(tasks, query.SortOrder)

	page, err := pagination.Paginate(tasks, pageSize, query.PageToken, taskFingerprint(query),
		func(t *models.Task) string { return t.ID })
	if err != nil {
		logging.FromContext(ctx).Warn("task list rejected", "error", err)
		return nil, err
	}

	paginatedTasks := make([]models.Task, 0, len(page.Items))
	for _, task := range page.Items {
		paginatedTasks = append(paginatedTasks, *task)
	}

	logging.FromContext(ctx).Debug("tasks listed",
		"total_count", page.Total,
		"returned", len(paginatedTasks),
		"page_size", pageSize,
	)

	return &models.ListTasksResponse{
		Tasks:         paginatedTasks,
		NextPageToken: page.NextToken,
		TotalCount:    page.Total,
	}, nil
}

// SearchTasks performs a case-insensitive full-text search across task titles,
// descriptions, and tags. Returns matching tasks ordered by relevance (title
// matches first, then description, then tags), ties broken by ID, paginated
// with opaque page tokens.
func (s *TaskService) SearchTasks(ctx context.Context, query models.SearchTasksQuery) (*models.SearchTasksResponse, error) {
	pageSize, err := pagination.NormalizePageSize(query.PageSize)
	if err != nil {
		logging.FromContext(ctx).Warn("task search rejected", "error", err)
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	q := strings.ToLower(query.Query)
	type scored struct {
		task  *models.Task
		score int
	}

	var matches []scored
	for _, task := range s.tasks {
		score := 0
		if strings.Contains(strings.ToLower(task.Title), q) {
			score += 3
		}
		if strings.Contains(strings.ToLower(task.Description), q) {
			score += 2
		}
		for _, tag := range task.Tags {
			if strings.Contains(strings.ToLower(tag), q) {
				score += 1
				break
			}
		}
		if score > 0 {
			matches = append(matches, scored{task: task, score: score})
		}
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].task.ID < matches[j].task.ID
	})

	page, err := pagination.Paginate(matches, pageSize, query.PageToken, pagination.Fingerprint("search", q),
		func(m scored) string { return m.task.ID })
	if err != nil {
		logging.FromContext(ctx).Warn("task search rejected", "error", err)
		return nil, err
	}

	tasks := make([]models.Task, 0, len(page.Items))
	for _, m := range page.Items {
		tasks = append(tasks, *m.task)
	}

	logging.FromContext(ctx).Debug("tasks searched",
		"total_count", page.Total,
		"returned", len(tasks),
	)

	return &models.SearchTasksResponse{
		Tasks:         tasks,
		TotalCount:    page.Total,
		Query:         query.Query,
		NextPageToken: page.NextToken,
	}, nil
}

// taskFilter holds the parsed (validated) forms of the string filters.
type taskFilter struct {
	createdAfter, createdBefore *time.Time
	updatedAfter, updatedBefore *time.Time
}

func parseTimeParam(field, value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, pagination.NewValidationError(field, "must be an RFC 3339 timestamp")
	}
	return &t, nil
}

// parseTaskFilter validates the filter parameters of a list query.
func parseTaskFilter(query models.ListTasksQuery) (taskFilter, error) {
	var f taskFilter
	var err error
	if query.Priority != "" && !query.Priority.IsValid() {
		return f, pagination.NewValidationError("priority", fmt.Sprintf("unknown priority %q", query.Priority))
	}
	if f.createdAfter, err = parseTimeParam("created_after", query.CreatedAfter); err != nil {
		return f, err
	}
	if f.createdBefore, err = parseTimeParam("created_before", query.CreatedBefore); err != nil {
		return f, err
	}
	if f.updatedAfter, err = parseTimeParam("updated_after", query.UpdatedAfter); err != nil {
		return f, err
	}
	if f.updatedBefore, err = parseTimeParam("updated_before", query.UpdatedBefore); err != nil {
		return f, err
	}
	if f.createdAfter != nil && f.createdBefore != nil && f.createdAfter.After(*f.createdBefore) {
		return f, pagination.NewValidationError("created_after", "must not be after created_before")
	}
	if f.updatedAfter != nil && f.updatedBefore != nil && f.updatedAfter.After(*f.updatedBefore) {
		return f, pagination.NewValidationError("updated_after", "must not be after updated_before")
	}
	return f, nil
}

// taskFingerprint identifies the filters and sort order of a list query.
func taskFingerprint(q models.ListTasksQuery) string {
	return pagination.Fingerprint("tasks", string(q.Status), q.AssignedTo, q.Tags, string(q.SortOrder),
		string(q.Priority), q.CreatedBy, q.CreatedAfter, q.CreatedBefore, q.UpdatedAfter, q.UpdatedBefore)
}

// inRange reports whether t lies within the inclusive [after, before] bounds.
func inRange(t time.Time, after, before *time.Time) bool {
	if after != nil && t.Before(*after) {
		return false
	}
	if before != nil && t.After(*before) {
		return false
	}
	return true
}

// filterTasks applies filters to the task list
func filterTasks(tasks []*models.Task, query models.ListTasksQuery, f taskFilter) []*models.Task {
	var filtered []*models.Task

	for _, task := range tasks {
		if query.Status != "" && task.Status != query.Status {
			continue
		}
		if query.Priority != "" && task.Priority != query.Priority {
			continue
		}
		if query.CreatedBy != "" && task.CreatedBy != query.CreatedBy {
			continue
		}
		if !inRange(task.CreatedAt, f.createdAfter, f.createdBefore) ||
			!inRange(task.UpdatedAt, f.updatedAfter, f.updatedBefore) {
			continue
		}
		if query.AssignedTo != "" {
			if task.AssignedTo == nil || *task.AssignedTo != query.AssignedTo {
				continue
			}
		}
		if query.Tags != "" && !hasAllTags(task, query.Tags) {
			continue
		}

		filtered = append(filtered, task)
	}

	return filtered
}

// hasAllTags reports whether the task carries every tag in the comma-separated list.
func hasAllTags(task *models.Task, csv string) bool {
	for _, tag := range strings.Split(csv, ",") {
		tag = strings.TrimSpace(tag)
		found := false
		for _, taskTag := range task.Tags {
			if taskTag == tag {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// dueDateLess orders by due date; tasks without one sort last in both
// directions. decided is false when the due dates do not order the pair.
func dueDateLess(a, b *models.Task, asc bool) (less, decided bool) {
	switch {
	case a.DueDate == nil && b.DueDate == nil:
		return false, false
	case a.DueDate == nil:
		return false, true
	case b.DueDate == nil:
		return true, true
	case a.DueDate.Equal(*b.DueDate):
		return false, false
	case asc:
		return a.DueDate.Before(*b.DueDate), true
	default:
		return a.DueDate.After(*b.DueDate), true
	}
}

// sortTasks sorts tasks based on the specified order. Every order falls back
// to (created_at asc, ID asc) so the result is fully deterministic, which
// pagination tokens rely on.
func sortTasks(tasks []*models.Task, order models.SortOrder) {
	sort.Slice(tasks, func(i, j int) bool {
		a, b := tasks[i], tasks[j]
		switch order {
		case models.SortOrderCreatedAtDesc:
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.After(b.CreatedAt)
			}
		case models.SortOrderDueDateAsc, models.SortOrderDueDateDesc:
			if less, decided := dueDateLess(a, b, order == models.SortOrderDueDateAsc); decided {
				return less
			}
		case models.SortOrderPriorityAsc:
			if a.Priority.GetValue() != b.Priority.GetValue() {
				return a.Priority.GetValue() < b.Priority.GetValue()
			}
		case models.SortOrderPriorityDesc:
			if a.Priority.GetValue() != b.Priority.GetValue() {
				return a.Priority.GetValue() > b.Priority.GetValue()
			}
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		return a.ID < b.ID
	})
}
