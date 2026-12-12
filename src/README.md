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
│   │   ├── task.go
│   │   ├── comment.go
│   │   └── validation.go  # custom validator tags
│   └── services/          # Business logic and typed errors
│       ├── task_service.go
│       ├── comment_service.go
│       └── errors.go
├── rest/                   # REST API implementation
│   └── server/            # HTTP handlers, router, validation and error mapping
│       ├── handlers.go
│       ├── router.go
│       ├── validation.go
│       └── errors.go
├── go.mod                  # Go module definition
└── README.md
```

## Prerequisites

- Go 1.26 or higher (see `go.mod`)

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
- `GET /api/v1/tasks/search?q=<text>` - Search tasks (query params: `q`, `page_size`)
- `GET /api/v1/tasks/stats` - Aggregate counts by status and priority
- `GET /api/v1/tasks/:id/comments` - List comments on a task
- `POST /api/v1/tasks/:id/comments` - Add a comment (`author`, `body`)
- `DELETE /api/v1/tasks/:id/comments/:commentId` - Delete a comment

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

## Input Validation

All validation failures return HTTP `400` (or `413`, see below) with code `VALIDATION_ERROR` and a
`details` array of `{field, message}` pairs that use the JSON/query parameter names:

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "Request validation failed",
    "details": [
      {"field": "title", "message": "must be at most 200 characters"},
      {"field": "tags[1]", "message": "must not be blank"}
    ]
  }
}
```

Raw internal/parser error text is never returned to clients. Unexpected failures return `500` with
`INTERNAL_ERROR` and a generic message.

### Rules

| Input | Rule |
|-------|------|
| `title` (create/update) | required on create; 1-200 characters, not blank |
| `description` | at most 2000 characters |
| `priority` | one of `low`, `medium`, `high`, `critical` (create default: `medium`) |
| `status` (update, `PATCH .../status`) | one of `pending`, `in_progress`, `completed`, `cancelled`, `on_hold` |
| `tags` | at most 20 tags, each non-blank and at most 50 characters |
| `assigned_to` | not blank, at most 100 characters |
| `due_date` | RFC 3339 timestamp, not the zero time |
| comment `author` | required, trimmed, 1-100 characters |
| comment `body` | required, trimmed, 1-5000 characters |
| `page_size` (list/search) | integer 1-100 (default 20) |
| `page_token` | non-negative integer (as returned in `next_page_token`) |
| list `status`, `sort_order` | must be a valid status / one of `created_at_asc`, `created_at_desc`, `due_date_asc`, `due_date_desc`, `priority_asc`, `priority_desc` |
| list `tags` | comma-separated, at most 20 non-blank tags of at most 50 characters |
| list `assigned_to` | at most 100 characters |
| search `q` | required, not blank, at most 200 characters |

Comment `author` and `body` are trimmed of surrounding whitespace before validation and storage.

### Malformed vs. unknown IDs (400 vs. 404)

- `:id` and `:commentId` must be canonical UUIDs (`8-4-4-4-12` hex digits). A **malformed** ID
  returns `400 VALIDATION_ERROR` with `field` set to `id` or `commentId`.
- A **well-formed** ID that does not exist returns `404 NOT_FOUND` (message such as `task not found`
  or `comment not found`).
- Path IDs are validated before the request body, so a malformed ID takes precedence.

### Request bodies

- Bodies are limited to 1 MiB; larger bodies return `413` with `VALIDATION_ERROR`
  (`field: "body"`). This is the only validation failure that is not a `400`.
- Create, update, status and comment bodies reject unknown JSON fields (the field is named in
  `details`), including fields that exist on responses but are not writable (e.g. `id`, `status` on
  create, `task_id` on comments). A body must contain exactly one JSON object.
- Malformed JSON, an empty body and wrong-typed values (e.g. `"title": 5`) are reported against
  `body` or the offending field.

### Behavior changes relative to earlier versions

These requests used to be accepted (or crashed/ignored silently) and now return `400`:
blank/whitespace titles, over-long descriptions, too many or blank tags, invalid `status` on
create-like bodies, unknown fields, an unparseable or negative `page_token` (previously ignored or
could panic), unknown `status`/`sort_order` list filters (previously ignored), whitespace-only
comment text, and malformed IDs (previously `404`).
A failed update no longer applies partial changes.

## Error Handling Internals

The service layer returns typed errors (`internal/services/errors.go`): `*NotFoundError` (matches
`errors.Is(err, services.ErrNotFound)`) and `*ValidationError` (matches `services.ErrValidation`,
carries `Field` and `Message`). The HTTP layer maps them with `errors.As` to `404 NOT_FOUND` and
`400 VALIDATION_ERROR` respectively. Services keep their own domain checks as defense in depth.

## Testing

```bash
go test -race -cover ./...
```

Tests use `testify`. `services.NewTaskServiceEmpty()` creates an unseeded service for tests;
`services.NewTaskService()` (used by the server) seeds two sample tasks.
