# CORE-094: Gemini runs hang with no output

Labels: `core`, `area:bifrostx`, `sprint-15`, `must-have`, `points:2`

## Description

`larp -p --model google/gemini-3.5-flash "…"` printed nothing for 120 s and had to be killed (2026-11-21); the same run on OpenRouter took seconds.

## Acceptance criteria

- [ ] Reproduce with `--mode json -v`; find whether the request, the stream or the event loop stalls
- [ ] A stalled stream ends with a `network` error instead of hanging (an idle timeout on the stream)
- [ ] Regression test with a fake Gemini server that stops sending

## Details

- **Sprint:** 15 (TUI as a daily driver)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-094:`
