# Task Management API

A small REST API for tasks and task comments, written in Go with Gin. Storage is in memory; there is no database.

## Layout

- `src/cmd/rest-server/main.go`: entry point, router setup and middleware.
- `src/rest/server/handlers.go`: HTTP handlers and route registration.
- `src/internal/services/`: business logic (`TaskService`, `CommentService`). Read `src/internal/services/AGENTS.md` before changing anything there.
- `src/internal/models/`: request, response and domain types.

## Commands

Run everything from `src/`:

```bash
go build ./...
go vet ./...
go test ./...
go run cmd/rest-server/main.go   # serves on $PORT, default 8080
```

## Rules

- Keep Go 1.21 compatibility. Don't raise the `go` line in `go.mod`.
- Don't add dependencies beyond Gin and `google/uuid` without saying why in the pull request.
- Every new or changed endpoint is listed in `src/README.md` under "API Endpoints", with its query parameters.
- Don't commit build output. `src/server` is an old binary; leave it alone and don't add new ones.
- Run `gofmt` and `go vet ./...` before you commit.
- Every handler logs failures with `slog.Error`.
