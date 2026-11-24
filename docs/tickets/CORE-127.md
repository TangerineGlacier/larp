# CORE-127: Subagents (the `subagent` tool, PLAN S1)

Labels: `core`, `area:agent`, `backlog`, `should-have`, `points:8`

## Description

A tool that hands work to a child agent with its own context and returns only its final report (PLAN S1). Started on the
`subagents-branch` (a `task` tool on the old approval gate) and ported onto the permission layer in pi's shape (D-100).

## Acceptance criteria

- [x] pi's `subagent` tool: `{agent, task}`, `{tasks}` (up to 8, four at a time) and `{chain}` with `{previous}`; a chain stops at its first failure; `cwd` refused
- [x] Agents are Markdown files (`name`, `description`, `tools`, `model`) in `$LARP_HOME/agents` and `.larp/agents`; a built-in read-only `scout` is the default; project agents need the person's approval once per session
- [x] A child runs under the parent's permission layer (`Layer.ForChild`): the same mode, rules and classifier; its questions reach the parent's approver titled `Subagent <name>:`; it starts with the parent's grants and its own stay its own; the classifier is shown the parent's user messages
- [x] Read-only agents run side by side, anything that can write runs alone; a child never has the `subagent` tool
- [x] Each child has its own session naming the parent's, hidden from `/resume` and `--continue`; the parent records a `larp.subagent` entry per child; the child's usage counts in the parent's totals (footer, `get_session_stats`)
- [x] Children get the decision layer and cache breakpoints; an agent's `model` may be a tier
- [x] Tests: unit (a fake runner), end to end with the real runner and the real permission layer, app wiring, a mutation check of the guarded behaviours
- [ ] `larp-rpc` offers the tool (it does not build its agent through `app`; with TUI-012). Moved to TUI-012: not needed to merge
- [ ] A view of a running child in the TUI (`/children`, or its transcript). Follow-up ticket: not needed to merge

## Details

- **Sprint:** backlog (after Phase 3, Sprint 19–20 permitting)
- **Estimate:** 8 points
- **Priority:** Should-have
- **Depends on:** CORE-101, CORE-102 (the permission layer), CORE-105 (tiers)
- **Blocks:** none
- **References:** `docs/subagents.md`, `DECISIONS.md` (D-100), `PLAN.md` (S1), `pi/` at `ab74d4624` (`examples/extensions/subagent`)

## Definition of done

- [x] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows). Windows has not been tried
- [x] Tried by hand in the TUI (2026-11-24): a write by a user agent that has the `write` tool shows the dialog titled `Subagent <name>: …` (see `docs/subagents.md`)
- [x] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [x] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [x] Commit message starts with `CORE-127:`
