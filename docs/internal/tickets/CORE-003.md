# CORE-003: CI: GitHub Actions on Linux, macOS, Windows

Labels: `core`, `area:infra`, `sprint-0`, `must-have`, `points:2`

## Description

One workflow: lint once (Linux), then build + `go test -race` + coverage on ubuntu, macOS and Windows, for the minimum Go (1.26) and `stable`. ripgrep is installed on one leg only so both grep/find backends are exercised.

## Acceptance criteria

- [ ] `.github/workflows/ci.yml` on push and pull_request; `actions/setup-go` with `go-version-file: core/go.mod` plus a `stable` leg
- [ ] golangci-lint-action job on ubuntu; build/test matrix {ubuntu, macos, windows}
- [ ] ripgrep installed on ubuntu, absent on macOS (comment explains why)
- [ ] `git config --global core.autocrlf false` before checkout on Windows
- [ ] Coverage profile uploaded as an artifact; `covercheck` gate runs on ubuntu
- [ ] Weekly scheduled job runs flaky-prone suites with `-count=20`

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-002
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-003:`
