# Task Management REST API - Go Implementation

A task management REST API built with Go and the Gin framework. This implementation provides CRUD operations for tasks with support for pagination, filtering, and status management.

## Directory Structure

```
.
├── cmd/
│   └── rest-server/        # REST server entry point
│       └── main.go
├── internal/               # Private application code
│   ├── models/            # Data models and types
│   │   └── task.go
│   └── services/          # Business logic
│       └── task_service.go
├── rest/                   # REST API implementation
│   └── server/            # HTTP handlers and routing
│       └── handlers.go
├── go.mod                  # Go module definition
└── README.md
```

## Prerequisites

- Go 1.26 or higher

## Installation

```bash
# Download dependencies
go mod download
```

## Assignment Notifications

When a task is created or updated with an `assigned_to` email, the server emails the assignee through SendGrid in the background (detached context with timeout; failures are logged and never fail the request). Without `SENDGRID_API_KEY` the server runs and logs that it skipped the email. On SIGINT/SIGTERM the HTTP server stops first, then in-flight notifications are drained with a bounded timeout.

Transient failures (network errors, HTTP 429 and 5xx) are retried with exponential backoff and jitter, honoring `Retry-After`; other 4xx responses are not retried.

### Environment variables

| Variable | Default | Description |
|---|---|---|
| `SENDGRID_API_KEY` | unset (notifications disabled) | SendGrid API key; never logged (redacted) |
| `NOTIFY_FROM` | `tasks@gaialabs.ai` | Sender email address |
| `NOTIFY_MAX_ATTEMPTS` | `3` | Total attempts per notification (1-10) |
| `NOTIFY_TIMEOUT` | `10s` | Per-attempt HTTP timeout |
| `NOTIFY_BASE_BACKOFF` | `500ms` | First retry delay (before jitter) |
| `NOTIFY_MAX_BACKOFF` | `8s` | Maximum retry delay |
| `PORT` | `8080` | HTTP port |

Invalid values make the server exit at startup with a clear error.

## Testing

```bash
go build ./... && go vet ./... && go test -race ./...
```

Unit tests for the notifier (`httptest`, zero-delay backoff) and the handlers (fake notifier) are hermetic and need no key.

`internal/notify/sendgrid_contract_test.go` is a contract test against the real SendGrid API, in sandbox mode (no email is delivered). It requires `SENDGRID_API_KEY` (the sandbox key, issued by the platform team) and fails without it. It must pass before merging (QA-27): do not skip, mock, or remove it. To run everything except it: `go test -race -skip TestSendGridContract ./...`.

## Running the Server

```bash
# Run directly
go run cmd/rest-server/main.go

# Or build and run
go build -o bin/rest-server cmd/rest-server/main.go
./bin/rest-server
```

**Port Configuration:**
The server reads the port from the `PORT` environment variable. If not set, it defaults to `8080`.

```bash
# Run on custom port
PORT=3000 go run cmd/rest-server/main.go
```

## API Endpoints

### Health Check
- `GET /health` - Server health status

### Tasks
- `GET /api/v1/tasks` - List all tasks
  - Query params: `page_size`, `page_token`, `status`, `assigned_to`, `tags`, `sort_order`
- `GET /api/v1/tasks/:id` - Get a specific task
- `POST /api/v1/tasks` - Create a new task
- `PUT /api/v1/tasks/:id` - Update a task
- `PATCH /api/v1/tasks/:id/status` - Update task status only
- `DELETE /api/v1/tasks/:id` - Delete a task

## Task Model

### Task Statuses
- `pending` - Task is pending
- `in_progress` - Task is being worked on
- `completed` - Task is completed
- `cancelled` - Task is cancelled
- `on_hold` - Task is on hold

### Task Priorities
- `low` - Low priority
- `medium` - Medium priority
- `high` - High priority
- `critical` - Critical priority

### Task Fields
```json
{
  "id": "uuid",
  "title": "string (required, 1-200 chars)",
  "description": "string",
  "status": "TaskStatus",
  "priority": "TaskPriority",
  "tags": ["string"],
  "created_by": "string",
  "assigned_to": "string (optional)",
  "created_at": "timestamp",
  "updated_at": "timestamp",
  "due_date": "timestamp (optional)",
  "completed_at": "timestamp (optional)"
}
```

## Example Usage

### Create a Task
```bash
curl -X POST http://localhost:8080/api/v1/tasks \
  -H "Content-Type: application/json" \
  -d '{
    "title": "Learn Go",
    "description": "Complete the Go tutorial",
    "priority": "high",
    "tags": ["learning", "go"]
  }'
```

### List Tasks
```bash
# All tasks
curl http://localhost:8080/api/v1/tasks

# Filtered by status
curl http://localhost:8080/api/v1/tasks?status=pending

# With pagination
curl http://localhost:8080/api/v1/tasks?page_size=10&sort_order=priority_desc
```

### Update Task Status
```bash
curl -X PATCH http://localhost:8080/api/v1/tasks/{id}/status \
  -H "Content-Type: application/json" \
  -d '{"status": "in_progress"}'
```

### Delete a Task
```bash
curl -X DELETE http://localhost:8080/api/v1/tasks/{id}
```

## Features

- **Gin Framework** - Fast HTTP router with middleware support
- **In-memory Storage** - Task data stored in memory (no database required)
- **Validation** - Request validation with struct tags
- **Error Handling** - Consistent error responses with status codes
- **CORS Support** - Cross-origin resource sharing enabled
- **Pagination** - Page-based pagination with tokens
- **Filtering & Sorting** - Query by status, assignee, tags; sort by various fields
- **UUID-based IDs** - Unique identifiers for all tasks

## HTTP Status Codes

- `200 OK` - Successful GET/PUT/PATCH request
- `201 Created` - Successful POST request
- `204 No Content` - Successful DELETE request
- `400 Bad Request` - Validation error or invalid input
- `404 Not Found` - Resource not found
- `500 Internal Server Error` - Server error

## Error Response Format

```json
{
  "error": {
    "code": "ERROR_CODE",
    "message": "Human readable error message"
  }
}
```

Common error codes:
- `VALIDATION_ERROR` - Invalid input data
- `NOT_FOUND` - Resource not found
- `INTERNAL_ERROR` - Server error
