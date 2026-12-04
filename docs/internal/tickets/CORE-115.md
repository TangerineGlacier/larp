# CORE-115: Cache warmer

Labels: `core`, `area:caching`, `sprint-19`, `nice-to-have`, `points:3`

## Description

Port pi's `cache-warmer.ts`: keep a session's prefix warm while the user is idle, within a budget.

## Acceptance criteria

- [x] Off by default; enabled per settings with a maximum spend
- [x] Warms only when the next request is likely (RPC/TUI host says the user is typing or idle less than the TTL)
- [x] Tests with a fake clock

## Details

- **Sprint:** 19 (Caching and tool selection (PLAN D2, D3))
- **Estimate:** 3 points
- **Priority:** Nice-to-have
- **Depends on:** CORE-113
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D2), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/coding-agent/src/core/cache-warmer.ts`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-115:`
