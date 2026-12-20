# Task Management REST API - Go Implementation

A task management REST API built with Go and the Gin framework. This implementation provides CRUD operations for tasks with support for pagination, filtering, and status management.

## Directory Structure

```
.
├── cmd/
│   └── rest-server/        # REST server entry point
├── internal/               # Private application code
│   ├── apperr/            # Typed domain errors (ErrNotFound, ErrValidation)
│   ├── config/            # PORT / GIN_MODE environment config
│   ├── middleware/        # CORS middleware
│   ├── models/            # Data models and types
│   ├── services/          # Business logic (in-memory store)
│   └── validation/        # Custom validators, binding-error translation
├── rest/
│   └── server/            # Routes, handlers (tasks.go, comments.go), error mapping
├── go.mod
└── README.md
```

## Prerequisites

- Go 1.24 or higher

## Installation

```bash
# Download dependencies
go mod download
```

## Running the Server

```bash
# Run directly
go run cmd/rest-server/main.go

# Or build and run
go build -o bin/rest-server cmd/rest-server/main.go
./bin/rest-server
```

**Port Configuration:**
The server reads the port from the `PORT` environment variable (integer 1-65535; default `8080`) and the Gin mode from `GIN_MODE` (`debug`, `release` or `test`; default `debug`). Invalid values stop startup with an error.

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
- **Validation** - validator/v10 struct tags plus custom validators; field-level details in error responses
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
    "message": "Human readable error message",
    "details": [{"field": "title", "message": "is required"}]
  }
}
```

`details` is present only for validation errors. Unknown routes return `404 NOT_FOUND` and unsupported methods `405 METHOD_NOT_ALLOWED` in the same envelope. Unexpected errors return `500 INTERNAL_ERROR` with a generic message; internals are never echoed.

Common error codes:
- `VALIDATION_ERROR` - Invalid input data
- `NOT_FOUND` - Resource not found
- `INTERNAL_ERROR` - Server error

## Validation

Validation uses validator/v10 through Gin binding. Custom validators cover `TaskStatus`, `TaskPriority`, `SortOrder`, tags, tag-list filters and page tokens; path IDs must be UUIDs. Existing limits are unchanged (title 1-200, comment author 1-100, comment body 1-5000, `page_size` 1-100).

### Behavior changes from validation

These inputs were accepted (or answered differently) before and are now rejected with `400 VALIDATION_ERROR`:

- Task and comment IDs in paths that are not UUIDs return 400 instead of 404 (all `/tasks/:id...` routes, including `:commentId`).
- `GET /tasks`: unknown `status` or `sort_order` values, a `page_token` that is not a non-negative integer, and a `tags` filter containing blank entries, commas-only entries, more than 20 tags or tags over 50 characters, were silently ignored; now 400.
- `GET /tasks/search`: `q` longer than 200 characters.
- Create/PUT: `tags` limited to 20 items, each non-blank, at most 50 characters and without commas; `assigned_to` at most 100 characters; PUT `status`/`priority` enum errors are now reported with field details at bind time.
- Malformed JSON and decoding errors return a fixed message (`malformed JSON request body`) rather than the decoder's text.
- Error messages for binding failures are now `validation failed` with the specifics in `details`.
- Unknown routes/methods return the JSON error envelope instead of Gin's plain-text 404 (and 405 instead of 404 for wrong methods).

## Testing

```bash
go test -race -cover ./...
```
