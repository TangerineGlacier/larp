# Thin wrappers around go commands for local development. CI runs the same go commands
# directly so it also works on Windows runners without make.

CORE        := ./core
# Put the toolchain selected by go.mod (GOTOOLCHAIN=auto) first on PATH. Without this,
# `go test -cover` on test-less packages spawns the system `go` and fails with a
# "compile version does not match go tool version" error when the two differ.
export PATH := $(shell cd $(CORE) && go env GOROOT)/bin:$(PATH)
LINT        := $(CURDIR)/bin/golangci-lint
LINT_SRC    := tools/go.mod tools/go.sum

.PHONY: build vet lint fmt fmt-check test test-linux cover check vulncheck run-example clean

$(LINT): $(LINT_SRC)
	cd tools && GOWORK=off go build -o $(LINT) github.com/golangci/golangci-lint/v2/cmd/golangci-lint

build:
	cd $(CORE) && go build ./...

vet:
	cd $(CORE) && go vet ./...

lint: $(LINT)
	cd $(CORE) && $(LINT) run ./...

fmt: $(LINT)
	cd $(CORE) && $(LINT) fmt ./...

fmt-check: $(LINT)
	@cd $(CORE) && diff=$$($(LINT) fmt --diff ./...); \
	if [ -n "$$diff" ]; then echo "$$diff"; echo "run 'make fmt'"; exit 1; fi

test:
	cd $(CORE) && go test -race ./...

## test-linux: run the suite on Linux in Docker (golang image), e.g. from a Mac.
test-linux:
	docker run --rm -v "$(CURDIR)":/src -w /src/core golang:1.27.4 go test -race ./...

## vulncheck: report known vulnerabilities reachable from the code (needs network).
vulncheck:
	cd $(CORE) && go run golang.org/x/vuln/cmd/govulncheck@latest ./...

cover:
	cd $(CORE) && go test -race -covermode=atomic -coverprofile=coverage.txt ./... && \
	go run ./internal/cmd/covercheck -profile coverage.txt -config coverage.json

## check: formatting, lint (incl. depguard), vet, build. Architecture rules run in `make test` (internal/archtest).
check: fmt-check lint vet build

run-example:
	cd $(CORE) && go run ./examples/minimal

clean:
	rm -rf bin $(CORE)/coverage.txt
