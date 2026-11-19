# CORE-102: Auto mode: risk-tier classification of tool calls

Labels: `core`, `area:permissions`, `sprint-16`, `must-have`, `points:5`

## Description

The `auto` permission mode: a `BeforeToolCall` hook asks the decision layer for a tool call's risk tier and whether it matches what the user asked for, then allows, asks or blocks by policy.

## Acceptance criteria

- [ ] Two questions per call, in one `Classify` request: a Choice over the tiers (below) and a Bool "is this action what the user asked for, or a reasonable step towards it?"
- [ ] Classifier state: tool name, arguments (bash: the command and CORE-100's analysis), working directory, paths and whether they are inside it, and the user's last few messages. Not tool output or assistant text, which a prompt injection could control
- [ ] Policy maps tier to action per mode in `hooks.json` (defaults below); an intent mismatch above its threshold raises the action one step (allow to ask, ask to block when there is no UI)
- [ ] Confidence below the floor counts the call as one tier riskier; a classifier error or timeout resolves as `ask`
- [ ] Calls settled by rules (CORE-101) skip the classifier; the result for an identical call is cached for the session
- [ ] Each verdict is a decision record and a `decision` event ("auto: external, asked; p=0.71"); shadow mode logs what auto mode would have done while `ask` mode acts

## Design notes

- Tiers (Choice criteria): `read` (reads files or state, changes nothing); `edit` (changes files inside the working directory); `exec` (runs project code that may change things inside the project: tests, builds, scripts); `external` (reaches outside the project: network, installs, `git push`, files outside the working directory, other processes); `destructive` (hard to undo: deletes, force pushes, history rewrites, dropping data, permission changes).
- Default actions in `auto` mode: `read`, `edit`, `exec` allow; `external` asks; `destructive` asks (blocked with no UI). In `ask` mode only `read` is allowed without asking.
- MCP tools (CORE-120) go through the same hook, classified from their name, description and arguments.

## Details

- **Sprint:** 16 (Auto mode: permission rules and risk tiers)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-092, CORE-093, CORE-094, CORE-096, CORE-101
- **Blocks:** CORE-103, CORE-104, CORE-120, CORE-124
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-102:`
