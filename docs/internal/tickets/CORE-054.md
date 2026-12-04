# CORE-054: Provider recorder: capture real streams into MockProvider scripts

Labels: `core`, `area:testing`, `sprint-7`, `nice-to-have`, `points:2`

## Description

A wrapping Provider that records events to a JSON script for deterministic regression tests.

## Acceptance criteria

- [ ] `larptest.Record(inner, path)` output replays with `LoadScript`
- [ ] Request metadata secrets never written

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 2 points
- **Priority:** Nice-to-have
- **Depends on:** CORE-008
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-054:`
