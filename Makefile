# Thin wrappers around go commands for local development. CI calls the go commands directly
# so it also works on Windows runners without make.

CORE := ./core
# Engine packages: everything except the Charm-facing edges (teabridge, cmd, examples).
ENGINE_PKGS := $(shell cd $(CORE) && go list ./... | grep -vE '/(teabridge|cmd|examples)(/|$$)')

.PHONY: build vet layering run-example check

build:
	cd $(CORE) && go build ./...

vet:
	cd $(CORE) && go vet ./...

## layering: engine packages must not depend on any charm.land module (ARCHITECTURE §2).
layering:
	@cd $(CORE) && bad=$$(go list -deps $(ENGINE_PKGS) | grep '^charm\.land/' || true); \
	if [ -n "$$bad" ]; then echo "engine packages import Charm:"; echo "$$bad"; exit 1; fi; \
	echo "layering ok: no charm.land imports in $(words $(ENGINE_PKGS)) engine packages"

run-example:
	cd $(CORE) && go run ./examples/minimal

## check grows into gofumpt + golangci-lint + archtest in CORE-002.
check: build vet layering
