# CORE-056: teabridge: Bubble Tea adapter for the event stream

Labels: `core`, `area:tui-bridge`, `sprint-1`, `should-have`, `points:2`

## Description

The integration point for the TUI teammate: turn the agent's event stream into Bubble Tea messages without ever blocking `Update`. The only core package that imports `charm.land/bubbletea/v2`.

## Acceptance criteria

- [ ] `teabridge.Subscribe(src) *Sub`; `Sub.Next() tea.Cmd` yields `EventMsg{Event}` or `ClosedMsg`
- [ ] Optional `Coalesce(d)` batches consecutive `TextDelta`/`ThinkingDelta` per message into one `EventMsg` per frame
- [ ] `examples/tea` is a ~100-line Bubble Tea program rendering a scripted run (viewport + spinner)
- [ ] Tested with a minimal model driving `Next()`; goleak clean when the program quits

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 2 points
- **Priority:** Should-have
- **Depends on:** CORE-010
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-056:`
