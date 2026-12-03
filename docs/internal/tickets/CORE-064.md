# CORE-064: Session projection and tree operations on v3

Labels: `core`, `area:session`, `sprint-9`, `must-have`, `points:3`

## Description

Rebuild the in-context view from v3 entries as pi's `session-manager.ts` does, and move resume, branch, fork and list onto it.

## Acceptance criteria

- [x] Projection applies `context_edit` and `compaction` entries and restores model and thinking level on resume
- [x] Fork sets `parentSession` in the new header; branch keeps working within a file
- [x] `label` and `session_info` replace larp's `metadata` entry; listing reads names from `session_info`
- [x] Refuses branch points that would leave tool calls without results (as today)

## Status (2026-11-12, uncommitted)

Done. Most of this ticket's criteria were met by CORE-063 (the compaction projection, `parentSession` on forks, `session_info` names in listings, the refusal of branch points that
would orphan tool calls). Added here: `contract.SessionContext{Messages, Model, ThinkingLevel}` and `Session.Context()` (`BuildContext` is kept and delegates);
`context_edit` is applied as in pi (latest edit wins, `null` leaves the entry out, an edit of a compaction entry is ignored, a replacement the role cannot carry is ignored);
the model is the later of the last `model_change` and the last assistant message, and the thinking level the last `thinking_level_change` ("off" if none), both following the
*path*, so a branch has its own. `Agent`: `FromSession` restores the session's level unless the caller sets one, and `New` records a `thinking_level_change` when the agent's level
differs. `ThinkingLevel` gained pi's `minimal`, `xhigh` and `max`.
Tests (both stores): edit cases, edits next to compaction, model and level on the path and on a branch, and the agent record/restore round trip.
Setting the level at runtime (`Agent.SetThinking`, RPC `set_thinking_level`) comes with CORE-067.


- **Sprint:** 9 (Pi sessions and RPC shape)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-063
- **Blocks:** CORE-065, CORE-067, CORE-070
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-064:`
