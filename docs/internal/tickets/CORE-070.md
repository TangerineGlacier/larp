# CORE-070: Compaction contract: per-message plan

Labels: `core`, `area:context`, `sprint-10`, `must-have`, `points:5`

## Description

Change `CompactionResult` from a prefix cut to a per-message plan so the decision model can keep, summarize or drop each message (D-060). The decision-model compactor itself comes with D0/D2.

## Acceptance criteria

- [x] `CompactionResult{Plan []Disposition (keep/summarize/drop), Summaries}`; each contiguous summarized run becomes one summary in place
- [x] Engine enforces: a tool call and its result share a disposition, the recent tail is kept, messages marked `pinned` (optional larp extra) are kept
- [x] Persisted as a pi `compaction` entry for the leading cut plus `context_edit` entries for the rest; resume rebuilds the same view
- [x] Digest and Summary compactors expressed as plans; an invalid plan falls back to the digest
- [x] Property test over random transcripts

## Status (2026-11-12, uncommitted)

Done, except that CI is unconfirmed, and with one thing the ticket text did not settle. `contract.CompactionResult` is now `{Plan []Disposition, Summaries, Details, Usage, Warning}` (`Summary` and `KeepFromIndex` are gone; `contract.PrefixPlan` builds the old prefix cut). `compaction.Resolve` validates and repairs a plan, only ever by
keeping more: tool calls share a disposition with their results (keep > summarize > drop), the **last message** (with its call or results) is kept, `pinned` messages are kept (a larp extra on user, assistant and tool-result messages), and an earlier compaction's summary is dropped only with a leading summary.
Split runs keep their summary on the first part, joined runs get their summaries joined. The engine (`agent/compact.go`) falls back to the digest when a plan cannot be repaired (with a `compaction_fallback` warning and the failed compactor's usage kept). Persistence: a pi `compaction` entry for the leading cut (when its messages hold a summary), then
`context_edit` entries for the rest; a `context_edit` replacement may carry a larp-only `summary` so a summarized run rebuilds as a summary message on resume (pi ignores it and shows the summary as content). With no leading cut the system messages stay in place, as the session's view has them.
Digest and Summary compactors return prefix plans. **Decision to confirm:** the ticket says "the recent tail is kept"; I read it as the last message and its tool group, not "from the last user message on", because the latter would make a long tool loop under one prompt impossible to compact (D-060 records this).
Tests: `compaction/plan_test.go` (accepts, repairs, splits and merges, old summary, invalid plans, and a property test over 5000 random transcripts and plans: invariants, only-keeps-more, idempotence), `agent/plan_test.go` (five plans on both stores that the session rebuilds exactly and a resumed agent continues from, plans composed over each other, the digest fallback,
pinned and tool pairs, and a property test of 300 random conversations with two random plans each, comparing memory to the session's rebuild), `session` projection of a summary edit, `contract` codec tests.

## Details

- **Sprint:** 10 (RPC parity, decision hooks, compaction contract, RC)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-064, CORE-069
- **Blocks:** CORE-071
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-070:`
