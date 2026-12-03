# CORE-069: Hooks for the decision layer

Labels: `core`, `area:extension`, `sprint-10`, `must-have`, `points:5`

## Description

Add the seams PLAN.md §3 needs (D-062). Additive to the extension API.

## Acceptance criteria

- [x] `PrepareRequest`: may change model, thinking level, active tools and messages for one request; runs before `TransformContext`
- [x] `FinishTurn`: returns continue or end, and may switch the model (sticky)
- [x] `BeforeCompact`: may adjust the compaction input or plan; `SessionEnd`: runs once when a session closes
- [x] Tool `exposure` (`active`, `deferred`); activating a deferred tool appends `toolsAdded`
- [x] Same fail-safe rules and `error{source: hook}` events as existing hooks; abort-matrix rows added
- [x] `docs/extensions.md` updated

## Status (2026-11-12, uncommitted)

Done, except that CI is unconfirmed. Contract (`contract/extension.go`): `PrepareRequestHook`/`RequestState`, `FinishTurnHook`/`TurnOutcome`/`TurnDecision`, `BeforeCompactHook`/`CompactionPrep`, `SessionEndHook`/`SessionEndInfo`, four new `ExtensionAPI` methods,
`ToolSpec.Exposure` (`active`/`deferred`) and `EndHook` ("hook") as a run end reason. Engine: `PrepareRequest` runs before `TransformContext` (it can route one request to another model with `Route`, set the thinking level for one request, change the declared tool set,
and edit or replace the messages; with no change the request is byte-identical); a changed tool set is written as a `toolsAdded`/`toolsRemoved` patch (so activating a deferred tool "appends `toolsAdded`", and the prefix before it is untouched); `FinishTurn` can end the run (`hook`),
continue with an injected user message (origin `extension`), and switch the model stickily (recorded as `model_change`; later turns and runs use it); `BeforeCompact` adjusts instructions and target or skips; `SessionEnd` runs once from `Agent.Close` after the last run
(bounded by `Options.SessionEndTimeout`, default 30 s). The fail-safe rules and `error{source: hook}` events match the existing hooks (codes `prepare_request`, `finish_turn`, `before_compact`).
Deviations to know: `SessionEnd` failures are logged, not events (no run is active, and the order checker rejects events outside a run); `BeforeCompact`'s messages are read-only until CORE-070 adds the plan; PrepareRequest's tool changes are not per-request but sticky through the transcript patch (a per-request override
would contradict D-054's stable prefix); `FinishTurn` is not called after an errored or aborted turn.
Tests: `agent/hooks_test.go` (thinking, routing, tools and exposure, messages, order with `TransformContext`, failures, every `FinishTurn` decision, `BeforeCompact` adjust/skip/fail/abort, `SessionEnd` once/order/failures/timeout, three abort-matrix rows), `extension/runner_test.go`.

## Details

- **Sprint:** 10 (RPC parity, decision hooks, compaction contract, RC)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-059, CORE-060
- **Blocks:** CORE-070, CORE-071
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-069:`
