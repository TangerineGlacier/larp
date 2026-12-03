# CORE-002: Tooling: golangci-lint v2, gofumpt, layering + no-`any` checks, coverage gate, `make check`

Labels: `core`, `area:infra`, `sprint-0`, `must-have`, `points:3`

## Description

Lint/format config and the scripts every later ticket relies on. Enforce the layering rule with `depguard`, doc comments with `revive`, and add two Go tests that guard architecture: an import-graph test and an AST test that rejects `any`/`interface{}` as a value type in exported APIs.

## Acceptance criteria

- [ ] `.golangci.yml` (v2): gofumpt + goimports formatters; linters incl. govet, staticcheck, errcheck, revive (`exported`), depguard, gocritic, errorlint, bodyclose
- [ ] depguard: `tool/...` cannot import `os`, `os/exec`, `syscall`; `contract` may import only stdlib; only `teabridge`, `cmd/...`, `examples/...` may import `charm.land/...` (each rule proven by a deliberately failing fixture run in the test)
- [ ] `internal/archtest`: import-graph test and no-`any` AST test, both in `go test ./...`
- [ ] `make check` = gofumpt check + golangci-lint + `go vet` + `go build ./...`; `make test` = `go test -race ./...`; `make cover` runs `internal/cmd/covercheck` with per-package thresholds (gates enabled per package as code lands)
- [ ] `larptest.VerifyNoLeaks(m)` helper wraps goleak for `TestMain`
- [ ] README "Developing" section lists the commands and the Go version

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-001
- **Blocks:** CORE-003
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-002:`
