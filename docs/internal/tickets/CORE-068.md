# CORE-068: RPC: queue modes, user bash, auto-compaction and auto-retry toggles

Labels: `core`, `area:rpc`, `sprint-10`, `must-have`, `points:3`

## Description

Add the pi commands that need small engine features.

## Acceptance criteria

- [x] `set_steering_mode` / `set_follow_up_mode` (`all` or `one-at-a-time`) and `clear_queue`, in the engine and RPC
- [x] `bash{command, excludeFromContext?}` / `abort_bash` record a `bashExecution` message
- [x] `set_auto_compaction`, `set_auto_retry`, `abort_retry`
- [x] Abort and steering tests extended for the new queue modes

## Status (2026-11-12, uncommitted)

Done, except that CI is unconfirmed. Engine: `Options.SteeringMode`/`FollowUpMode` and `SetSteeringMode`/`SetFollowUpMode` (default one-at-a-time, as in pi; `all` is the old behaviour), `ClearQueue` (texts), `SetAutoCompaction`/`AutoCompaction`,
`SetAutoRetry`/`AbortRetry` (forwarded to a provider that implements the new `contract.RetryController`, the `larptest` mock does), `AddBash` (held back during a run, flushed before `agent_end`). `builtin.RunUserBash` runs a command with the bash tool's
limits and spill file. RPC: `clear_queue`, `set_steering_mode`, `set_follow_up_mode`, `set_auto_compaction`, `set_auto_retry`, `abort_retry`, `bash` (answers when the command ends, so `abort_bash` can reach it), `abort_bash`; the settings follow the connection
across session switches; `get_state` now has `steeringMode`, `followUpMode` and `autoCompactionEnabled`. Decision D-063 records the default change, why retries stay with the provider, and the bash design.
Gaps: no `bash_execution_update` streaming (no larp event for it); engine-level retry does not exist by decision (D-020).
Tests: `agent/queue_test.go` (modes for both queues, mode change while queued, abort leaves the queue alone, `ClearQueue`, toggles, retry forwarding, `AddBash` idle/held back/closed), `rpc/commands_test.go` (modes through the wire and across a new session, `clear_queue`,
toggles, `bash` with exit codes, `excludeFromContext`, `abort_bash`, held back during a run, shutdown while a command runs), `tool/builtin` `TestRunUserBash`.

## Details

- **Sprint:** 10 (RPC parity, decision hooks, compaction contract, RC)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-066, CORE-062
- **Blocks:** CORE-071
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-068:`
