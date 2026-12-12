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

- Go 1.25 or higher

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
The server reads the port from the `PORT` environment variable. If not set, it defaults to `8080`. It must be an integer in 1..65535.

`GIN_MODE` (`debug`, `release` or `test`) defaults to `release`; the server no longer forces debug mode. `CORS_ALLOWED_ORIGIN` (e.g. `https://example.com`) restricts the CORS origin; it defaults to `*`. Invalid values make the server exit at startup.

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
- `DELETE /api/v1/tasks/:id` - Delete a task (204)

### Search
- `GET /api/v1/tasks/search?q=term&page_size=20` - Case-insensitive substring search. Results are ranked by score: title match +3, description match +2, any tag match +1; ties are ordered by ID. `q` is trimmed and required (1-200 chars). Response: `{"tasks": [...], "total_count": n, "query": "term"}`; `page_size` limits the returned tasks (`total_count` is the number of matches).

### Stats
- `GET /api/v1/tasks/stats` - Aggregate counts: `{"total": n, "by_status": {...}, "by_priority": {...}}`.

### Comments
- `GET /api/v1/tasks/:id/comments` - List comments in creation order: `{"comments": [...], "total": n}`
- `POST /api/v1/tasks/:id/comments` - Add a comment (`author` 1-100 chars, `body` 1-5000 chars); returns 201
- `DELETE /api/v1/tasks/:id/comments/:commentId` - Delete a comment (204)

Creating a task returns `201` with a `Location: /api/v1/tasks/{id}` header. Moving a task to `completed` sets `completed_at`; moving it out of `completed` clears it.

## Validation Rules

Invalid input returns `400` with `VALIDATION_ERROR` and per-field details.

| Field | Rule |
|-------|------|
| `title` | Required on create; trimmed length 1-200 chars; blank (whitespace only) rejected |
| `description` | Max 2000 chars |
| `status` | One of `pending`, `in_progress`, `completed`, `cancelled`, `on_hold` (body, update and `status` filter) |
| `priority` | One of `low`, `medium`, `high`, `critical` |
| `sort_order` | One of `created_at_asc`, `created_at_desc`, `due_date_asc`, `due_date_desc`, `priority_asc`, `priority_desc` |
| `tags` (body) | Max 20 tags; each 1-30 chars, starting with a letter or digit, then letters, digits, `_`, `.` or `-` |
| `tags` (query) | Comma separated; blank entries rejected; max 500 chars |
| `assigned_to` | Max 100 chars |
| `due_date` | RFC 3339 timestamp; must not be in the past when set on create or update (existing tasks with an already-past date are unaffected until the date is changed) |
| `page_size` | Integer 1-100 (default 20), also for search |
| `page_token` | Non-negative integer offset as returned in `next_page_token`; negative or non-numeric values are rejected |
| `:id`, `:commentId` | Must be valid UUIDs; malformed values return 400 (well-formed but unknown IDs return 404) |
| comment `author` / `body` | Required; max 100 / 5000 chars |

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
    "message": "Human readable error message",
    "details": [
      {"field": "title", "message": "must be between 1 and 200 characters"}
    ]
  }
}
```

`details` is always an array (empty for `NOT_FOUND` and `INTERNAL_ERROR`). Field names are the JSON/query parameter names.

Common error codes:
- `VALIDATION_ERROR` - Invalid input data
- `NOT_FOUND` - Resource not found
- `INTERNAL_ERROR` - Server error

## Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8080` | Listen port, integer 1..65535 |
| `GIN_MODE` | `release` | `debug`, `release` or `test` |
| `CORS_ALLOWED_ORIGIN` | `*` | Allowed CORS origin |

## Development

Run from this directory (`src/`):

```bash
make build           # compile to bin/rest-server
make vet             # go vet
make lint            # golangci-lint (config: .golangci.yml, staticcheck enabled)
make test            # go test ./...
make race-test       # go test -race -cover ./... (needs cgo/gcc; used by CI)
make cover           # coverage profile
make coverage-check  # fail if services or validation coverage < 80%
make tidy            # go mod tidy
```

CI (`.github/workflows/ci.yml`) runs build, vet, golangci-lint, `go test -race -cover` and the coverage floor on every push and pull request.
