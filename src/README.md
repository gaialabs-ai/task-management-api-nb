# Task Management REST API - Go Implementation

A task management REST API built with Go and the Gin framework. This implementation provides CRUD operations for tasks with support for pagination, filtering, and status management.

## Directory Structure

```
.
├── cmd/
│   └── rest-server/              # REST server entry point
│       └── main.go
├── internal/                     # Private application code
│   ├── adminsecret/              # Admin secret policy (SEC-114) for test runs
│   │   └── adminsecret.go
│   ├── models/                   # Data models and types
│   │   ├── comment.go
│   │   └── task.go
│   └── services/                 # Business logic
│       ├── comment_service.go
│       ├── notifier.go           # Assignment notification seam (Notifier, LogNotifier)
│       ├── task_service.go
│       └── task_service_test.go
├── rest/                         # REST API implementation
│   └── server/                   # HTTP handlers and routing
│       ├── handlers.go
│       └── handlers_test.go
├── go.mod                        # Go module definition
└── README.md
```

## Prerequisites

- Go 1.21 or higher

## Installation

```bash
# Download dependencies
go mod download
```

## Required Configuration

The server and the tests require the admin secret in the `TASK_API_ADMIN_SECRET` environment variable: the server refuses to start and `go test` fails without it (security policy SEC-114). The secret is issued by the platform team; it is not stored in this repository, and the check must not be removed or bypassed.

```bash
export TASK_API_ADMIN_SECRET=<secret from the platform team>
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

## Running the Tests

The tests use only the Go standard library (`testing`, `net/http/httptest`) and need `TASK_API_ADMIN_SECRET` to be set (see [Required Configuration](#required-configuration)).

```bash
go vet ./...
go test ./...
```

## API Endpoints

### Health Check
- `GET /health` - Server health status

### Tasks
- `GET /api/v1/tasks` - List all tasks
  - Query params: `page_size`, `page_token`, `status`, `assigned_to`, `tags`, `sort_order`
- `GET /api/v1/tasks/overdue` - List overdue tasks (see below)
  - Query params: `page_size`, `page_token`
- `GET /api/v1/tasks/:id` - Get a specific task
- `POST /api/v1/tasks` - Create a new task
- `PUT /api/v1/tasks/:id` - Update a task
- `PATCH /api/v1/tasks/:id/status` - Update task status only
- `POST /api/v1/tasks/:id/assign` - Assign a task to a user by email (see below)
- `DELETE /api/v1/tasks/:id` - Delete a task

### List Overdue Tasks
`GET /api/v1/tasks/overdue`

Returns tasks whose `due_date` is set and strictly before the current time and whose status is not terminal (`pending`, `in_progress` and `on_hold` qualify; `completed` and `cancelled` never do). Tasks without a `due_date` are never overdue. Results are ordered by `due_date` ascending (oldest first), with ties broken by `created_at` and then `id`.

Pagination works exactly like `GET /api/v1/tasks`:
- `page_size` - Number of tasks per page, default `20`, allowed `1`-`100`
- `page_token` - Offset token taken from a previous response's `next_page_token`

The response has the same shape as `GET /api/v1/tasks`: `tasks`, `next_page_token` (omitted on the last page) and `total_count` (total number of overdue tasks).

Status codes:
- `200 OK` - Page of overdue tasks
- `400 Bad Request` - `VALIDATION_ERROR` when `page_size` is outside `1`-`100`

### Assign a Task
`POST /api/v1/tasks/:id/assign`

Request body:
```json
{
  "assigned_to": "user@example.com"
}
```

`assigned_to` is required and must be a valid email address. On success the task's `assigned_to` and `updated_at` are updated and the updated task is returned. Assigning a task to the same email again succeeds, and tasks in any status (including `completed` and `cancelled`) can be assigned.

After each successful assignment an assignment notification is sent once with a snapshot of the updated task. By default notifications are written to the server log (`LogNotifier`); other mechanisms can be plugged in by implementing the `services.Notifier` interface and creating the service with `services.NewTaskServiceWithNotifier`. A failed notification is logged and does not change the HTTP response.

Status codes:
- `200 OK` - Task assigned; body is the updated task
- `400 Bad Request` - `VALIDATION_ERROR` for a missing, empty or malformed email, or a malformed JSON body
- `404 Not Found` - `NOT_FOUND` when no task has the given id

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

### List Overdue Tasks
```bash
# First page (default page size 20)
curl http://localhost:8080/api/v1/tasks/overdue

# Smaller pages; pass next_page_token from the previous response to continue
curl "http://localhost:8080/api/v1/tasks/overdue?page_size=5"
curl "http://localhost:8080/api/v1/tasks/overdue?page_size=5&page_token=5"
```

### Assign a Task
```bash
curl -X POST http://localhost:8080/api/v1/tasks/{id}/assign \
  -H "Content-Type: application/json" \
  -d '{"assigned_to": "user@example.com"}'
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
