# Contributing

Thanks for helping improve the Task Management API. The Go module lives in `src/`; see [`src/README.md`](src/README.md) for the API and project layout.

## Prerequisites

- Go 1.21 or higher

## Setup

```bash
cd src && go mod download
```

## Running tests

```bash
cd src && go test ./...
```

Also make sure the project still builds:

```bash
cd src && go build ./...
```

## Submitting changes

1. Create a branch for your change.
2. Add or update tests alongside your code.
3. Run the build and test commands above and confirm they pass.
4. Open a pull request describing what changed and why.
