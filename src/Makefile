# Run from src/ (the Go module root).
GOLANGCI_LINT_VERSION ?= v2.5.0
COVERAGE_MIN          ?= 80
COVER_PKGS            := ./internal/services ./internal/validation
BIN                   := bin/rest-server

.PHONY: build vet lint test race-test cover coverage-check run tidy

build:
	go build -o $(BIN) ./cmd/rest-server

vet:
	go vet ./...

# Uses golangci-lint if installed, otherwise runs the pinned version via go run.
lint:
	@if command -v golangci-lint >/dev/null 2>&1; then golangci-lint run ./...; \
	else go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run ./...; fi

test:
	go test ./...

# CI target: -race requires cgo and a C compiler (gcc).
race-test:
	go test -race -cover ./...

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -n 1

# Fails when services or validation fall below COVERAGE_MIN percent.
coverage-check:
	@fail=0; for pkg in $(COVER_PKGS); do \
	  pct=$$(go test -cover $$pkg | sed -n 's/.*coverage: \([0-9.]*\)%.*/\1/p'); \
	  echo "$$pkg: $$pct% (min $(COVERAGE_MIN)%)"; \
	  awk -v p="$$pct" -v m="$(COVERAGE_MIN)" 'BEGIN{exit !(p+0 >= m+0)}' || fail=1; \
	done; exit $$fail

run:
	go run ./cmd/rest-server

tidy:
	go mod tidy
