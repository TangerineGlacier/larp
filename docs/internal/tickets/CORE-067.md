# CORE-067: RPC: pi's session, model and state commands

Labels: `core`, `area:rpc`, `sprint-10`, `must-have`, `points:5`

## Description

Add the pi commands that read or change sessions, models and thinking level.

## Acceptance criteria

- [x] `get_available_models`, `cycle_model`, `set_thinking_level`, `cycle_thinking_level`, `get_available_thinking_levels`
- [x] `get_session_stats`, `switch_session`, `clone`, `get_fork_messages`, `get_entries{since?}`, `get_tree`, `get_last_assistant_text`, `set_session_name`, `get_commands`
- [x] Thinking level persisted as `thinking_level_change` entries
- [x] Not added: `export_html` (PLAN non-goal) and `extension_ui_request` (comes with D3)

## Status (2026-11-12, uncommitted)

Done, except that CI is unconfirmed. New RPC commands (`rpc/commands.go`): `get_available_models`, `cycle_model`, `set_thinking_level`, `cycle_thinking_level`, `get_available_thinking_levels`, `get_session_stats`, `clone`,
`get_fork_messages`, `get_entries{since?}`, `get_tree`, `get_last_assistant_text`, `set_session_name`, `get_commands`; `switch_session` came with CORE-066. Engine: `Agent.SetThinking` (clamps to the model, records a `thinking_level_change` entry only on a change,
`ErrBusy` during a run) and `Agent.ContextUsage`. Contract: `SupportedThinkingLevels`, `ClampThinkingLevel`, `ValidThinkingLevel`, and the data types `SessionStats`, `ContextUsage`, `ForkMessage`, `SessionTreeNode`, `ModelCycleResult`, `RPCSlashCommand`.
`set_model` and `cycle_model` re-clamp the level to the new model. `export_html` and `extension_ui_request` are not added, as the ticket says.
Gaps, all in `docs/rpc.md`: the model list is `rpc.Options.Models` (the real catalog is CORE-082), so with none configured `cycle_model` answers `null`; `xhigh`/`max` clamp to `high` because `ModelInfo` has no per-model level map; `get_commands` is empty until CORE-086;
pi's `thinking_level_changed` event has no larp counterpart (the flat event set is unchanged, D-003). `clone` on a session whose leaf is its first entry copies it as it is, since a larp session always starts with a model entry.
Tests: `rpc/commands_test.go` (every command, busy handling, persistence across a resume, tree shape and labels), `contract` and `agent` tests for the level helpers and `SetThinking`, the `session` conformance scenario.

## Details

- **Sprint:** 10 (RPC parity, decision hooks, compaction contract, RC)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-066, CORE-064
- **Blocks:** CORE-071
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-067:`
