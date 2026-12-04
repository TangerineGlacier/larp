# CORE-041: Token estimation and context budget

Labels: `core`, `area:context`, `sprint-6`, `must-have`, `points:2`

## Description

Estimate request size: last real `InputTokens` + chars/4 for newer messages, 1600 per image.

## Acceptance criteria

- [ ] `compaction.Estimate(req)` documented as approximate; within ±25% of committed reference counts on fixtures
- [ ] `ShouldCompact` uses `ContextWindow − max(MaxOutputTokens, 16k)` and a configurable threshold
- [ ] Settings `{Enabled, ReserveTokens, KeepRecentTokens}`

## Details

- **Sprint:** 6 (Context: compaction, system prompt, extensions)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-014
- **Blocks:** CORE-042
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-041:`
