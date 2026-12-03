# CORE-084: cmd/larp: print and JSON modes (PLAN M4)

Labels: `core`, `area:cli`, `sprint-13`, `must-have`, `points:5`

## Description

A usable command-line harness.

## Acceptance criteria

- [x] `larp -p "…"` prints the final answer; `--mode json` streams events as JSON lines
- [x] Flags for model, thinking level, working directory, and continuing or resuming a session
- [x] Built with Fang/Cobra like `larp-rpc`

## Details

- **Sprint:** 13 (Usable harness and skills)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-080
- **Blocks:** CORE-087
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-084:`
