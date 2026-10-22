# CORE-043: SummaryCompactor: LLM-written summary with digest fallback

Labels: `core`, `area:context`, `sprint-6`, `should-have`, `points:3`

## Description

A compactor that asks the current provider to summarize the dropped turns using a structured prompt; falls back to the digest on error, abort or over-length output.

## Acceptance criteria

- [ ] Summary prompt asks for goal, decisions, files touched, open tasks; output capped
- [ ] Uses the same `ModelProvider`; its usage is reported in a `usage` event tagged as compaction
- [ ] Fallback to DigestCompactor on error, with a non-fatal `error` event

## Details

- **Sprint:** 6 (Context: compaction, system prompt, extensions)
- **Estimate:** 3 points
- **Priority:** Should-have
- **Depends on:** CORE-042
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-043:`
