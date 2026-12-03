# CORE-045: Extension API: tools, BeforeToolCall, AfterToolCall, TransformContext, events, prompt

Labels: `core`, `area:extensions`, `sprint-6`, `must-have`, `points:5`

## Description

`Extension.Setup(api)` and the hook runner per ARCHITECTURE §3.6, with fail-safe isolation.

## Acceptance criteria

- [ ] `Options.Extensions`; `Setup` called in order before the first run; a Setup error fails `agent.New`
- [ ] BeforeToolCall: first `Block` wins → `IsError` with reason; `ModifyArgs` chained and re-validated
- [ ] AfterToolCall: field-wise override, chained
- [ ] TransformContext: chained over deep copies; `Options.TransformContext` runs last
- [ ] Hook error or panic → fail-safe per §3.6 + `ErrorEvent{hook}` naming the extension
- [ ] `api.Tools().Replace(bash)` overrides the built-in
- [ ] Hooks receive the run ctx

## Details

- **Sprint:** 6 (Context: compaction, system prompt, extensions)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-023, CORE-044, CORE-015
- **Blocks:** CORE-046, CORE-047, CORE-050
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-045:`
