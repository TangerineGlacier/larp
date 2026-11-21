# CORE-104: Light terminals

Labels: `core`, `area:tui`, `sprint-16`, `nice-to-have`, `points:2`

## Description

The palette and glamour's style assume a dark background.

## Acceptance criteria

- [ ] The background is detected (`tea.BackgroundColorMsg`) and the palette, glamour style and code style follow it; `LARP_THEME=light|dark` overrides

## Details

- **Sprint:** 16 (TUI controls and reach)
- **Estimate:** 2 points
- **Priority:** Nice-to-have
- **Depends on:** none
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-104:`
