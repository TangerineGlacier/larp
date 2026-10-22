# CORE-030: Edit not-found hints: whitespace/indent mismatch and nearest fuzzy match

Labels: `core`, `area:tools`, `sprint-4`, `must-have`, `points:3`

## Description

When `oldText` is not found, explain why so the model can fix it in one retry. Never applies a fuzzy match.

## Acceptance criteria

- [ ] Whitespace-insensitive match (trailing spaces, tabs vs spaces, indentation level) → hint naming the mismatch and the line range
- [ ] Unicode-normalized match (NFKC, smart quotes, dashes, NBSP) → hint naming the differing characters
- [ ] Otherwise nearest window by line-level similarity (≥ 0.6) → hint with line range and a ±3-line excerpt of the actual text
- [ ] Hint search capped (files > 1 MB: whitespace hint only) so it runs < 50 ms on a 10k-line file
- [ ] No candidate → `oldText not found in path; re-read the file`

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-029
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-030:`
