# CORE-103: Long transcripts stay fast

Labels: `core`, `area:tui`, `sprint-16`, `should-have`, `points:3`

## Description

PLAN M7's note: re-render only the streaming message, on a ~50 ms tick, and cache finished ones.

## Acceptance criteria

- [ ] Finished messages are rendered once per width; the streaming one at most every 50 ms
- [ ] A 2,000-message session scrolls and streams without visible lag; a benchmark records render time per frame in `docs/perf.md`

## Details

- **Sprint:** 16 (TUI controls and reach)
- **Estimate:** 3 points
- **Priority:** Should-have
- **Depends on:** CORE-099
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-103:`
