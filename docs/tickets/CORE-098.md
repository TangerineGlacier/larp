# CORE-098: Footer: context, cost, cache and thinking; /thinking

Labels: `core`, `area:tui`, `sprint-15`, `must-have`, `points:3`

## Description

PLAN M7's status footer.

## Acceptance criteria

- [ ] The footer shows the context in use against the window (`Agent.ContextUsage`), the session cost, cache-read tokens and the thinking level
- [ ] `/thinking [level]` sets the level (clamped to the model; ctrl+t cycles)
- [ ] Retries (`ProviderRetry`) and compaction show as states with their reason

## Details

- **Sprint:** 15 (TUI as a daily driver)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-089
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-098:`
