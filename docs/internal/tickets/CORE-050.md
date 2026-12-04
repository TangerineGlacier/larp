# CORE-050: Docs pass: README, contracts.md, events.md, rpc.md, Go doc completeness

Labels: `core`, `area:docs`, `sprint-7`, `must-have`, `points:3`

## Description

Docs match code; examples are executable.

## Acceptance criteria

- [ ] revive `exported` rule clean (every exported identifier documented)
- [ ] Docs code snippets mirrored by `Example*` tests that compile and run
- [ ] README: quick start, architecture link, teammate integration guide (incl. Bubble Tea via teabridge)

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-045
- **Blocks:** CORE-051
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-050:`
