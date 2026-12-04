# CORE-053: Docker ExecEnv reference implementation (spike)

Labels: `core`, `area:exec`, `sprint-7`, `nice-to-have`, `points:3`

## Description

Prove the ExecEnv seam by running all tools inside a container via `docker exec`.

## Acceptance criteria

- [ ] Tool test suites pass against it on Linux CI (optional job)
- [ ] No tool code changed to make it work

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 3 points
- **Priority:** Nice-to-have
- **Depends on:** CORE-024
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-053:`
