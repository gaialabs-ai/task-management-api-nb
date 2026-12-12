package models

import "time"

// AuditAction identifies the kind of mutation an audit entry records.
type AuditAction string

const (
	AuditActionCreated       AuditAction = "created"
	AuditActionUpdated       AuditAction = "updated"
	AuditActionStatusChanged AuditAction = "status_changed"
	AuditActionDeleted       AuditAction = "deleted"
)

// FieldChange is a field-level old/new pair. A nil OldValue means the field was
// unset before the change; a nil NewValue means it is unset afterwards.
type FieldChange struct {
	Field    string      `json:"field"`
	OldValue interface{} `json:"old_value"`
	NewValue interface{} `json:"new_value"`
}

// AuditEntry is one immutable record of a task mutation.
type AuditEntry struct {
	ID        string        `json:"id"`
	TaskID    string        `json:"task_id"`
	Action    AuditAction   `json:"action"`
	Actor     string        `json:"actor"`
	RequestID string        `json:"request_id,omitempty"`
	Changes   []FieldChange `json:"changes"`
	Timestamp time.Time     `json:"timestamp"`
}

// ListAuditQuery represents query parameters for listing audit entries
type ListAuditQuery struct {
	PageSize  int    `form:"page_size,default=20" binding:"min=1,max=100"`
	PageToken string `form:"page_token"`
}

// ListAuditResponse represents the response for listing audit entries of a task
type ListAuditResponse struct {
	Entries []AuditEntry `json:"entries"`
	Total   int          `json:"total"`

	NextPageToken string `json:"next_page_token,omitempty"`
}
