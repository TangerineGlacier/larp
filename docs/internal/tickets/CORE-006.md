# CORE-006: Contracts: Event union + docs/events.md + fixture streams

Labels: `core`, `area:contracts`, `sprint-0`, `must-have`, `points:3`

## Description

Define every engine event (ARCHITECTURE §3.3) with `EventMeta{Seq, TS, RunID}`, the ordering guarantees, and recorded fixture streams so the TUI and web UI can build before the loop exists.

## Acceptance criteria

- [ ] `Event` sealed interface + one struct per event type; `EventType` constants; `UnmarshalEvent`
- [ ] `docs/events.md`: every event with when it fires, fields, example JSON, and the §3.3 ordering rules
- [ ] `larptest/testdata/streams/*.jsonl` (embedded with `go:embed`): text reply, parallel tools, bash streaming, abort mid-tool, provider error; `larptest.FixtureStream(name) []contract.Event`
- [ ] Round-trip test over all fixture events
- [ ] TUI and web-UI teammates reviewed `events.md` (blocking for freeze)

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-004
- **Blocks:** CORE-009, CORE-010
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-006:`
