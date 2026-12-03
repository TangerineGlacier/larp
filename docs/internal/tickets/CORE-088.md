# CORE-088: Bug-bash buffer

Labels: `core`, `area:testing`, `sprint-13`, `must-have`, `points:5`

## Description

Time for integration bugs from teammates moving to contract 2.0 and from real-model use.

## Acceptance criteria

- [x] Every bug fixed has a regression test

## Status (2026-11-13)

Bugs found and fixed so far, each with a regression test:
- A tool hidden by a `PrepareRequest` hook was declared again every turn (`agent/review_fixes_test.go`, `TestPrepareRequestHiddenToolStaysHidden`).
- Compaction after a context overflow could summarize away the request that overflowed (`TestOverflowCompactionKeepsTheRequest`, `compaction` `TestResolveKeepsTheLastSentMessage`).
- Routed requests were not recorded, so a resume silently used the routed model (`TestRoutesAreRecordedAndCarryOverOnResume`).
- `bifrostx` leaked one goroutine per request (an uncancelled `BifrostContext`; caught by goleak in `bifrostx` tests).
- A 429 saying "Too many tokens" was classified as a context overflow (`bifrostx` `TestProviderErrorMapping`).
- govulncheck: three vulnerabilities reachable through Bifrost, fixed by Go 1.27.4 and two dependency bumps (D-025).

Real-model use (the other half of this ticket) waits for an API key.

## Details

- **Sprint:** 13 (Usable harness and skills)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-088:`
