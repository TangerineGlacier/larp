# CORE-041: Token estimation and context budget

Labels: `core`, `area:context`, `sprint-6`, `must-have`, `points:2`

## Description

Estimate context size before each provider call: last real `usage.inputTokens` + chars/4 for newer messages (images counted at a fixed 1600 tokens).

## Acceptance criteria

- [ ] `estimateTokens(request)` documented as approximate; within ±25% of a reference tokenizer on fixture conversations (fixture counts committed)
- [ ] `shouldCompact(estimate, model, settings)` uses `contextWindow − max(maxOutputTokens, 16k)` and a configurable threshold
- [ ] Settings: `compaction: {enabled, reserveTokens, keepRecentTokens}`

## Details

- **Sprint:** 6 (Context: compaction, system prompt, extensions)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-014
- **Blocks:** CORE-042
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-041:`
