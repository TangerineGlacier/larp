# CORE-059: Migrate the engine to pi message shapes

Labels: `core`, `area:agent`, `sprint-8`, `must-have`, `points:5`

## Description

Move every package onto the CORE-058 types in one cut-over (D-056: no deprecation window).

## Acceptance criteria

- [x] Assembler, loop, tools, compaction (digest and summary), headless, rpc, teabridge and examples compile and pass on the new types
- [x] `larptest.MockProvider` script format and every fixture stream regenerated; `CheckEventOrder` and `AssertConsistent` unchanged in meaning
- [x] `docs/events.md` examples regenerated from the fixtures
- [x] Coverage gates in `core/coverage.json` still met

## Status (2026-11-12, uncommitted)

Done. Because Go identifiers were kept, only strings and fixtures changed. Migrated: the five event-stream fixtures (through the
codec, so they stay byte-exact), the headless golden sequence, the MockProvider script vocabulary (`stop`: `stop`/`toolUse`/`length`;
usage keys `input`/`output`), the JSON examples in `events.md`, `rpc.md` and `contracts.md`, and test literals. Event names
(`tool_call_start`, …) and event fields are unchanged (D-055). `make check` (0 issues), `go test -race ./...` and a Windows vet are green.
`contractVersion` in the fixtures is still `1.0.0` until CORE-071.

## Details

- **Sprint:** 8 (Unblock and pi message shapes)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-058
- **Blocks:** CORE-062, CORE-066, CORE-069, CORE-073, CORE-077
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-059:`
