# CORE-016: examples/minimal: engine + MockProvider with Lip Gloss output

Labels: `core`, `area:examples`, `sprint-1`, `must-have`, `points:2`

## Description

A runnable example proving the engine works end to end. It is not the TUI: it prints each event as a styled line with Lip Gloss and logs with `charm.land/log`. Grows each sprint (`-scenario` flag).

## Acceptance criteria

- [ ] `go run ./examples/minimal` prints one styled line per event: seq, type, short summary
- [ ] `-json` prints raw JSON lines (pipeable to `jq`)
- [ ] Sprint 1 scenario: scripted MockProvider + an `echo` demo tool
- [ ] Smoke test runs it via `go run` and checks for `agent_end` (CI)

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-015
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-016:`
