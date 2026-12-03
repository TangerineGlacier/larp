# CORE-035: Integration test: read → edit → bash in a temp repo with golden event sequence

Labels: `core`, `area:testing`, `sprint-4`, `must-have`, `points:3`

## Description

The flagship end-to-end test from the spec.

## Acceptance criteria

- [ ] Temp Go module with a failing test; MockProvider script: read, parallel read of test file, edit fix, `go test ./...`, final text
- [ ] Final file bytes asserted exactly
- [ ] Full event-type sequence vs `testdata/sequences/read-edit-bash.golden` (seq/ts normalized; `-update` flag)
- [ ] Every event JSON round-trips
- [ ] Runs on all 3 OSes

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-034
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-035:`
