# Services: instructions for coding agents

These rules apply to everything under `src/internal/services/` and to the handler code that calls it.

## Errors are sentinel values, never text

- Every error a service can return is a sentinel declared in `src/internal/services/errors.go`, for example:

  ```go
  var (
      ErrTaskNotFound    = errors.New("task not found")
      ErrCommentNotFound = errors.New("comment not found")
      ErrInvalidInput    = errors.New("invalid input")
  )
  ```

  Create the file if it doesn't exist yet, and add a new sentinel there when you need a new kind of failure. Add context by wrapping: `fmt.Errorf("task %s: %w", id, ErrTaskNotFound)`.
- Handlers choose the HTTP status and error code with `errors.Is`. Never decide a status by comparing or searching the error's text (`err.Error() == ...`, `strings.Contains(err.Error(), ...)`).
- Some older code still builds errors with plain `fmt.Errorf` and matches their text in the handlers. When you change a function that does this, move it to sentinels in the same change. Don't copy the old pattern into new code.

## Other rules

- Services know nothing about HTTP: no Gin imports, no status codes.
- Services that read or write shared state hold the service's mutex for the whole operation.
- Timestamps are UTC: `time.Now().UTC()`.
