# CORE-027: Abort test matrix at every loop stage

Labels: `core`, `area:testing`, `sprint-3`, `must-have`, `points:3`

## Description

Table-driven test cancelling at each labelled point via `MockProvider.PauseAt` and tool latches.

## Acceptance criteria

- [ ] Stages: before first provider call, during TransformContext, after Start, mid text, mid thinking, mid tool-call args, after Done before tools, during BeforeToolCall, during shared tools, during bash with grandchild, during AfterToolCall, between turns, during steering injection
- [ ] Each case: consistency invariant, single `AgentEnd{aborted}`, goleak clean, no live child processes, agent reusable
- [ ] Green on all 3 OSes; weekly `-count=20` job with zero flakes

## Details

- **Sprint:** 3 (Bash, abort, and steering)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-026
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-027:`
