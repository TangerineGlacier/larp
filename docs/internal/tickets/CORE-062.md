# CORE-062: Pi's coding-agent message roles

Labels: `core`, `area:contract`, `sprint-9`, `must-have`, `points:3`

## Description

Add pi's `AgentMessage` roles from `packages/coding-agent/src/core/messages.ts` and their conversion to model messages (pi's `convertToLlm`).

## Acceptance criteria

- [x] `compactionSummary{summary, tokensBefore, timestamp}` replaces the `UserMessage` with `origin: compaction_summary`
- [x] `branchSummary{summary, fromId, timestamp}`
- [x] `bashExecution{command, output, exitCode, cancelled, truncated, fullOutputPath?, excludeFromContext?, timestamp}` (used by RPC `bash`, CORE-068)
- [x] `custom{customType, content, display, details?, timestamp}` for extension-injected messages
- [x] Conversion to provider messages matches pi's tests for each role

## Status (2026-11-12, uncommitted)

Done. `contract/agentmsg.go` adds `CompactionSummaryMessage`, `BranchSummaryMessage`, `BashExecutionMessage` and `CustomMessage` (pi's JSON, optional larp `id`),
and `LLMMessage`/`LLMMessages` (pi's `convertToLlm`, with pi's exact wording). `providerView` converts before every request, so a provider
only sees user, assistant, toolResult and system messages. The compaction summary is no longer a `UserMessage` with an `origin`:
`OriginCompactionSummary` is gone, `CompactionResult.Summary` and `CompactionEntry.Summary` are `*CompactionSummaryMessage`, the digest and
summary compactors produce it (and carry an earlier one forward), the estimator trusts usage only after the latest summary's timestamp, and
the digest/transcript renderers understand all four roles. `Agent.Messages()` returns these roles (they are conversation).
Tests: goldens for each role, pi-written messages (including string `content` and `fromId: null`), every conversion text, an excluded `!!` command,
and an engine test that the request carries only the four provider roles. The 3 `bashExecution` messages in pi's fixtures now decode.
Not yet produced by the engine: branch summaries (CORE-064 decides) and user-run bash (CORE-068).


- **Sprint:** 9 (Pi sessions and RPC shape)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-059
- **Blocks:** CORE-063, CORE-068
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-062:`
