# CORE-038: Agent ↔ session wiring: persist as you go, resume

Labels: `core`, `area:agent`, `sprint-5`, `must-have`, `points:3`

## Description

Persist every message, model change and compaction as it happens; construct an Agent from a session.

## Acceptance criteria

- [ ] `MessageEnd` persisted before it is emitted
- [ ] Aborted runs persist consistent state
- [ ] `agent.FromSession(ctx, s, opts)` restores messages and model (via the provider registry when available)
- [ ] Write failure → fatal `ErrorEvent{session}` + run cancelled
- [ ] `AgentStart.SessionID` set

## Details

- **Sprint:** 5 (Sessions and RPC)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-037, CORE-026
- **Blocks:** CORE-039, CORE-042
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-038:`
