# Task Management REST API - Go Implementation

A task management REST API built with Go and the Gin framework. This implementation provides CRUD operations for tasks with support for pagination, filtering, and status management.

## Directory Structure

```
.
├── cmd/
│   └── rest-server/        # REST server entry point
│       └── main.go
├── internal/               # Private application code
│   ├── config/            # Environment-based configuration (PORT, GIN_MODE, LOG_*)
│   │   └── config.go
│   ├── logging/           # slog setup, context helpers, Gin middleware
│   │   ├── logging.go     # New, WithLogger/FromContext, WithRequestID/RequestIDFromContext
│   │   └── middleware.go  # RequestID, RequestLogger, Recovery
│   ├── models/            # Data models and types
│   │   ├── task.go
│   │   └── comment.go
│   └── services/          # Business logic (context-aware, no Gin dependency)
│       ├── task_service.go
│       └── comment_service.go
├── rest/                   # REST API implementation
│   └── server/            # HTTP handlers, routing and middleware wiring
│       ├── handlers.go
│       └── router.go      # NewRouter(logger, taskService) - also used by tests
├── go.mod                  # Go module definition
└── README.md
```

## Prerequisites

- Go 1.21 or higher (structured logging uses the standard library `log/slog`, added in Go 1.21)

## Installation

```bash
# Download dependencies
go mod download
```

## Lifecycle

```bash
# Install dependencies
go mod download

# Build everything
go build ./...

# Run the server
go run cmd/rest-server/main.go

# Healthcheck (with the server running)
curl http://localhost:8080/health
curl http://localhost:8080/api/v1/tasks

# Test (with the race detector)
go test -race ./...
```

To produce a binary: `go build -o bin/rest-server ./cmd/rest-server` (the `bin/` directory is git-ignored).

## Configuration

Configuration is read from environment variables:

| Variable     | Default                                  | Description |
|--------------|------------------------------------------|-------------|
| `PORT`       | `8080`                                   | HTTP listen port |
| `GIN_MODE`   | unset (debug)                            | Gin mode: `debug`, `release` or `test` |
| `LOG_LEVEL`  | `info`                                   | `debug`, `info`, `warn` or `error` |
| `LOG_FORMAT` | `json` if `GIN_MODE=release`, else `text` | `json` or `text` |

```bash
# Run on custom port with JSON debug logs
PORT=3000 LOG_LEVEL=debug LOG_FORMAT=json go run cmd/rest-server/main.go
```

## Logging and Request IDs

Logging uses `log/slog` (text in development, JSON in production) and writes to stdout.

- Every request gets an ID. The `X-Request-ID` request header is used if present
  (printable ASCII, up to 128 chars); otherwise a UUID is generated. The ID is always
  returned in the `X-Request-ID` response header.
- The request ID and a request-scoped logger are stored in the request `context.Context`
  (`logging.RequestIDFromContext`, `logging.FromContext`). Service methods take `ctx` as
  their first argument and log through the context logger, so every line carries `request_id`.
- Each request produces one access log line with `method`, `path`, `status`, `latency` and
  `request_id`. Only metadata is logged - never request bodies or query strings.
- Panics are recovered, logged with a stack trace, and answered with a generic
  `500 {"error":{"code":"INTERNAL_ERROR",...}}` response (no panic details are exposed).

Middleware order: `RequestID`, `RequestLogger`, `Recovery`, CORS.

## API Endpoints

### Health Check
- `GET /health` - Server health status

### Tasks
- `GET /api/v1/tasks` - List all tasks
  - Query params: `page_size`, `page_token`, `status`, `assigned_to`, `tags`, `sort_order`
- `GET /api/v1/tasks/search` - Search tasks (`q` required, optional `page_size`)
- `GET /api/v1/tasks/stats` - Task counts by status and priority
- `GET /api/v1/tasks/:id` - Get a specific task
- `POST /api/v1/tasks` - Create a new task
- `PUT /api/v1/tasks/:id` - Update a task
- `PATCH /api/v1/tasks/:id/status` - Update task status only
- `DELETE /api/v1/tasks/:id` - Delete a task

### Comments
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
- **Structured Logging** - `log/slog` with request IDs, request logging and panic recovery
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
