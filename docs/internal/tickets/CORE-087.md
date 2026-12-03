# CORE-087: End to end on a real task (PLAN M4 done-when)

Labels: `core`, `area:testing`, `sprint-13`, `must-have`, `points:2`

## Description

Use `larp -p` with a real model to fix a small real bug.

## Acceptance criteria

- [x] Run documented in the Sprint 13 review: model, cost, turns, what went wrong

## Status (2026-11-24)

Done. `larp -p` with DeepSeek V4.1 Flash (OpenRouter) fixed a real larp bug, the evict hook's `maxItems` and
`minSavedTokens` order (fixed in `110f53e`), from a symptom-only report: 12 turns, $0.0061, the same fix, and a
regression test of its own; `110f53e`'s test passes against it. Written up in the Sprint 13 review (SPRINT_PLAN §8).

### First run (2026-11-21)

On OpenRouter's free router (`openrouter/openrouter/free`, $0) with a planted bug (`add` returning `a - b`):
`larp -p` diagnosed it with one `read`, and the TUI fixed it (TUI-005): a denied edit took 3 turns, 8.4k in / 423 out;
the allowed retry took 3 turns, 5.7k in / 332 out. What went wrong: a `google/gemini-3.5-flash` run hung with no output;
that was an API key problem, not larp.

## Details

- **Sprint:** 13 (Usable harness and skills)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-084, CORE-085
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-087:`
