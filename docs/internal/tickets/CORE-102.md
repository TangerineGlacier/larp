# CORE-102: Auto mode: risk-tier classification of tool calls

Labels: `core`, `area:permissions`, `sprint-16`, `must-have`, `points:5`

## Description

The `auto` permission mode: a `BeforeToolCall` hook asks the decision layer for a tool call's risk tier and whether it matches what the user asked for, then allows, asks or blocks by policy.

## Acceptance criteria

- [x] Two questions per call, in one `Classify` request: a Choice over the tiers (below) and a Bool "is this action what the user asked for, or a reasonable step towards it?" *(Changed by D-083, 2026-11-21: `tier` is asked alone; `intent` is a second request made only when the tier would be allowed, and is off by default.)*
- [x] Classifier state: tool name, arguments (bash: the command and CORE-100's analysis), working directory, paths and whether they are inside it, and the user's last few messages. Not tool output or assistant text, which a prompt injection could control
- [x] Policy maps tier to action per mode in `hooks.json` (defaults below); an intent mismatch above its threshold raises the action one step (allow to ask, ask to block when there is no UI)
- [x] Confidence below the floor counts the call as one tier riskier; a classifier error or timeout resolves as `ask`
- [x] Calls settled by rules (CORE-101) skip the classifier; the result for an identical call is cached for the session
- [x] Each verdict is a decision record and a `decision` event ("auto: external, asked; p=0.71"); shadow mode logs what auto mode would have done while `ask` mode acts

## Design notes

- Tiers (Choice criteria): `read` (reads files or state, changes nothing); `edit` (changes files inside the working directory); `exec` (runs project code that may change things inside the project: tests, builds, scripts); `external` (reaches outside the project: network, installs, `git push`, files outside the working directory, other processes); `destructive` (hard to undo: deletes, force pushes, history rewrites, dropping data, permission changes).
- Default actions in `auto` mode: `read`, `edit`, `exec` allow; `external` asks; `destructive` asks (blocked with no UI). In `ask` mode only `read` is allowed without asking.
- MCP tools (CORE-120) go through the same hook, classified from their name, description and arguments.

- **As built:** `core/decide/permission.go` (D-082) and `permission.Decider` in `core/permission`. It is not a `BeforeToolCall` hook of its own: the permission layer asks it after hard deny and allow rules and before the mode, because an ask returned by an earlier hook cannot be undone by a later one. `decide.Layer.PermissionDecider()` builds it from `hooks.permission`. Where the text differs: the policy's actions are read from `actions.auto.<tier>` only (the classifier acts in auto mode only), and "ask to block when there is no UI" is the engine's own refusal of an ask with no approver, not a separate step. An answer below the floor of the tier that gave it counts as one tier riskier. Tested with the mock classifier at every branch of the policy, through an agent in auto and shadow modes, and through `larp` with an unreachable backend (the fail-safe). Also run live against llama-server (Bonsai-27B Q1_0): eight calls, each tier and the intent check came out as expected (D-082). Latency was about 7 s per classification on that model; the bake-off (CORE-124) is where backends are compared.

## Details

- **Sprint:** 16 (Auto mode: permission rules and risk tiers)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-092, CORE-093, CORE-094, CORE-096, CORE-101
- **Blocks:** CORE-103, CORE-104, CORE-120, CORE-124
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-102:`
