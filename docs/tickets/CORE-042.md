# CORE-042: Compaction hook + DigestCompactor default; full history kept on disk

Labels: `core`, `area:context`, `sprint-6`, `must-have`, `points:5`

## Description

Wire the `Compactor` interface into the loop (threshold, `context_overflow` error, manual `compact()`), choose safe cut points, persist a `compaction` entry, and ship the deterministic default.

## Acceptance criteria

- [ ] Cut point never separates a tool call from its result (property test over random transcripts)
- [ ] `compaction_start`/`compaction_end` events; `compaction` session entry; on-disk history unchanged (all prior entries still present)
- [ ] Context after compaction = `[summary, ...kept]`; next provider request verified via `mock.requests`
- [ ] `context_overflow` provider error → compact + retry once; second overflow → fatal error
- [ ] `DigestCompactor` digest includes user requests, files read/written/edited, commands with exit codes, last assistant text; bounded to `targetTokens`
- [ ] Abort during compaction leaves context and session unchanged
- [ ] Compactor returning `null` → continue without compaction + warning event

## Details

- **Sprint:** 6 (Context: compaction, system prompt, extensions)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-041, CORE-038
- **Blocks:** CORE-043
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-042:`
