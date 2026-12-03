# CORE-001: Go workspace scaffold: go.work, core module, package skeleton

Labels: `core`, `area:infra`, `sprint-0`, `must-have`, `points:2`

## Description

Create the Go workspace and the `core` module with every package from ARCHITECTURE §2 as a compiling skeleton (a `doc.go` with a package doc comment). Wire `examples/minimal` and `cmd/larp-rpc` as buildable `main` packages that use Charm (Lip Gloss, Fang) from day one.

## Acceptance criteria

- [ ] `go.work` at the repo root with `use ./core`; `core/go.mod` module `github.com/sreevatsansridhar/larp/core`, `go 1.26.0`
- [ ] Every package in ARCHITECTURE §2 exists with a `doc.go` package comment; `go build ./...` and `go vet ./...` pass
- [ ] `contract.ContractVersion` constant exists (`0.0.0` until CORE-009)
- [ ] `go run ./examples/minimal` prints a Lip Gloss-styled banner with the contract version; `go run ./cmd/larp-rpc --help` renders via Fang
- [ ] Engine packages import no `charm.land/...` module (checked with `go list -deps`)
- [ ] `.gitignore`, `.gitattributes` (LF; byte-exact `testdata/`), `.editorconfig`, `Makefile` with `build`/`run-example` targets committed

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** CORE-002, CORE-004, CORE-019
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-001:`
