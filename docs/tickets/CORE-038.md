# CORE-038: Agent ↔ session wiring: persist as you go, resume from a session

Labels: `core`, `area:agent`, `sprint-5`, `must-have`, `points:3`

## Description

The Agent appends every message, model change and compaction to its `Session` as it happens, and can be constructed from an existing session.

## Acceptance criteria

- [ ] Each `message_end` is persisted before the next event is emitted (persist-then-emit for messages)
- [ ] Aborted runs persist consistent state (synthetic results included)
- [ ] `Agent.fromSession(session, opts)` restores messages and the last model (via `ModelResolver` if supplied)
- [ ] Session write failure → fatal `error` event and run aborted
- [ ] `agent_start.sessionId` populated

## Details

- **Sprint:** 5 (Sessions and RPC)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-037, CORE-026
- **Blocks:** CORE-039, CORE-042
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-038:`
