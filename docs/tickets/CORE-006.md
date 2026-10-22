# CORE-006: Contracts: AgentEvent union + docs/events.md

Labels: `core`, `area:contracts`, `sprint-0`, `must-have`, `points:3`

## Description

Define every engine event (ARCHITECTURE §3.3) with the shared `{seq, ts, runId}` base, ordering guarantees, and ship recorded fixture streams so UI teammates can build before the loop exists.

## Acceptance criteria

- [ ] `AgentEvent` discriminated union with all event types from ARCHITECTURE §3.3; `AgentEventType` and `EventOf<T>` helper types exported
- [ ] `docs/events.md` documents every event: when it fires, fields, an example JSON payload, and the ordering guarantees (§3.3 list)
- [ ] `test/fixtures/events/` contains hand-written JSONL streams: simple text reply, parallel tools, bash streaming, abort mid-tool, provider error; exported via `@larp/core/testing` as `fixtureStreams`
- [ ] Type test: `AgentEvent` assignable to `JsonValue`
- [ ] TUI and web-UI teammates have reviewed `events.md` (blocking for freeze)

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-004
- **Blocks:** CORE-009, CORE-010
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-006:`
